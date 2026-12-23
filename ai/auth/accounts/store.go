// Package accounts adds named credentials without changing the provider-keyed
// compatibility store. Documents and stores are supplied by the embedding assembly.
package accounts

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/OrdalieTech/orb/ai/auth"
	docport "github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/internal/jsonwire"
)

const DefaultID = "default"

// MaxSize bounds the accounts document in every backend.
const MaxSize = 1 << 20

type Account struct {
	ID, Provider, Name string
	Type               auth.CredentialType
	Active             bool
	// Pause is set while the provider's last refusal keeps the account out of use on this device.
	Pause *Pause
}

type record struct {
	ID         string           `json:"id"`
	Provider   string           `json:"provider"`
	Name       string           `json:"name"`
	Credential *auth.Credential `json:"credential"`
}

type document struct {
	Version  int               `json:"version"`
	Accounts []record          `json:"accounts"`
	Active   map[string]string `json:"active"`
	Ambient  map[string]bool   `json:"ambient,omitempty"`
	Names    map[string]string `json:"names,omitempty"`
	Removed  map[string]string `json:"removed,omitempty"`
	Rotation map[string]int    `json:"rotation,omitempty"`
	// Chosen counts each provider's explicit choices of an account on this device.
	Chosen map[string]int `json:"chosen,omitempty"`
	// Paused holds this device's refused accounts, by pauseKey, until an answer or a new sign-in.
	Paused map[string]Pause `json:"paused,omitempty"`
}

type Store struct {
	document docport.Document
	base     auth.CredentialStore
}

// NewStoreWithDocument performs no I/O; an unused capability creates no documents.
func NewStoreWithDocument(document docport.Document, base auth.CredentialStore) *Store {
	if base == nil {
		base = auth.NewMemoryStore(nil)
	}
	return &Store{document: document, base: base}
}

func (s *Store) load() (document, error) {
	data, err := s.document.Read(context.Background())
	if err != nil {
		return document{}, err
	}
	return decodeDocument(data)
}

func decodeDocument(data []byte) (document, error) {
	d := document{Version: 1, Active: map[string]string{}}
	if len(data) == 0 {
		return d, nil
	}
	if len(data) > MaxSize || json.Unmarshal(data, &d) != nil || d.Version != 1 || d.Active == nil {
		return d, errors.New("invalid accounts file")
	}
	seen := map[string]string{}
	for _, a := range d.Accounts {
		if a.ID == "" || a.ID == DefaultID || a.Provider == "" || a.Credential == nil || seen[a.ID] != "" {
			return d, errors.New("invalid account record")
		}
		seen[a.ID] = a.Provider
	}
	for provider, id := range d.Active {
		if seen[id] != provider {
			return d, errors.New("selected account is missing")
		}
	}
	return d, nil
}

func (s *Store) update(ctx context.Context, change func(*document) error) error {
	return s.document.Update(ctx, func(data []byte) ([]byte, error) {
		d, err := decodeDocument(data)
		if err != nil {
			return nil, err
		}
		if err = change(&d); err != nil {
			return nil, err
		}
		data, err = json.Marshal(d)
		if len(data) > MaxSize {
			return nil, errors.New("accounts store exceeds 1 MiB")
		}
		return data, err
	})
}

func (s *Store) Accounts(ctx context.Context) ([]Account, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	defaults, err := s.base.List(ctx)
	if err != nil {
		return nil, err
	}
	hasBase := make(map[string]bool, len(defaults))
	rows := make([]Account, 0, len(defaults)+len(d.Accounts))
	for _, a := range defaults {
		hasBase[a.ProviderID] = true
		credential, err := s.base.Read(ctx, a.ProviderID)
		if err != nil {
			return nil, err
		}
		name := d.Names[a.ProviderID]
		if name == "" {
			name = credentialName(credential)
		}
		rows = append(rows, Account{ID: DefaultID, Provider: a.ProviderID, Name: name, Type: a.Type, Active: d.Active[a.ProviderID] == "", Pause: d.pause(a.ProviderID, DefaultID)})
	}
	autoActive := map[string]bool{}
	for _, a := range d.Accounts {
		selected := d.Active[a.Provider]
		active := selected == a.ID
		if selected == "" && !d.Ambient[a.Provider] && !hasBase[a.Provider] && !autoActive[a.Provider] {
			active, autoActive[a.Provider] = true, true
		}
		rows = append(rows, Account{ID: a.ID, Provider: a.Provider, Name: a.Name, Type: a.Credential.Type, Active: active, Pause: d.pause(a.Provider, a.ID)})
	}
	numberUnnamed(rows)
	return rows, nil
}

// numberUnnamed tells a provider's accounts that nothing names apart: Default, Default 2.
func numberUnnamed(rows []Account) {
	seen := map[string]int{}
	for i, row := range rows {
		if row.Name != unnamed {
			continue
		}
		if seen[row.Provider]++; seen[row.Provider] > 1 {
			rows[i].Name = fmt.Sprintf("%s %d", unnamed, seen[row.Provider])
		}
	}
}

func (s *Store) Add(ctx context.Context, provider, name string, credential *auth.Credential) (Account, error) {
	if provider == "" || credential == nil || (credential.Type != auth.CredentialAPIKey && credential.Type != auth.CredentialOAuth) {
		return Account{}, errors.New("provider and credential are required")
	}
	explicitName := strings.TrimSpace(name)
	name = explicitName
	if name == "" {
		name = credentialName(credential)
	}
	if len(name) > 128 {
		return Account{}, errors.New("account name is too long")
	}
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return Account{}, err
	}
	result := Account{ID: hex.EncodeToString(idBytes), Provider: provider, Name: name, Type: credential.Type, Active: true}
	base, err := s.base.Read(ctx, provider)
	if err != nil {
		return Account{}, err
	}
	matchedDefault := false
	if base != nil && sameCredential(base, credential) {
		_, err = s.base.Modify(ctx, provider, func(current *auth.Credential) (*auth.Credential, error) {
			matchedDefault = current != nil && sameCredential(current, credential)
			if matchedDefault {
				return credential, nil
			}
			return current, nil
		})
		if err != nil {
			return Account{}, err
		}
	}
	err = s.update(ctx, func(d *document) error {
		delete(d.Ambient, provider)
		if matchedDefault {
			result.ID = DefaultID
			if explicitName != "" {
				if d.Names == nil {
					d.Names = map[string]string{}
				}
				d.Names[provider] = explicitName
				delete(d.Removed, defaultNamePrefix+provider)
			} else if existing := d.Names[provider]; existing != "" {
				result.Name = existing
			}
			delete(d.Active, provider)
			d.resume(provider, DefaultID)
			return nil
		}
		for i, a := range d.Accounts {
			if a.Provider == provider && sameCredential(a.Credential, credential) {
				result.ID = a.ID
				generated := a.Name == "" || a.Name == credentialName(a.Credential)
				d.Accounts[i].Credential = credential.Clone()
				if explicitName != "" || generated {
					d.Accounts[i].Name = name
				}
				result.Name = d.Accounts[i].Name
				d.Active[provider] = a.ID
				delete(d.Removed, a.ID)
				d.resume(provider, a.ID)
				return nil
			}
		}
		d.Accounts = append(d.Accounts, record{ID: result.ID, Provider: provider, Name: name, Credential: credential.Clone()})
		d.Active[provider] = result.ID
		delete(d.Removed, result.ID)
		return nil
	})
	return result, err
}

// Login stores a fresh sign-in and selects it: as the provider's default credential, the one pi
// reads too, while the provider has none and no account is this login; otherwise as Add does, so
// another login becomes another account and the same one again updates its own.
func (s *Store) Login(ctx context.Context, provider string, credential *auth.Credential) (Account, error) {
	base, err := s.base.Read(ctx, provider)
	if err != nil {
		return Account{}, err
	}
	d, err := s.load()
	if err != nil {
		return Account{}, err
	}
	if base != nil || credential == nil || slices.ContainsFunc(d.Accounts, func(a record) bool { return a.Provider == provider && sameCredential(a.Credential, credential) }) {
		return s.Add(ctx, provider, "", credential)
	}
	if _, err := s.base.Modify(ctx, provider, func(*auth.Credential) (*auth.Credential, error) { return credential, nil }); err != nil {
		return Account{}, err
	}
	if err := s.Select(ctx, provider, DefaultID); err != nil {
		return Account{}, err
	}
	return Account{ID: DefaultID, Provider: provider, Name: cmp.Or(d.Names[provider], credentialName(credential)), Type: credential.Type, Active: true}, nil
}

// ApplyNames overlays stored display names on accounts synthesized by a host.
func (s *Store) ApplyNames(rows []Account) error {
	d, err := s.load()
	if err != nil {
		return err
	}
	for i, row := range rows {
		if name := d.Names[accountNameKey(row.Provider, row.ID)]; name != "" {
			rows[i].Name = name
		}
	}
	return nil
}

func accountNameKey(provider, id string) string {
	// Existing default overrides use the provider alone.
	if id == DefaultID {
		return provider
	}
	return provider + "\x00" + id
}

func (s *Store) Rename(ctx context.Context, provider, id, name string) error {
	name = strings.TrimSpace(name)
	if len(name) > 128 {
		return errors.New("account name is too long")
	}
	if provider == "" || id == "" || strings.ContainsRune(provider+id, '\x00') {
		return errors.New("invalid account identity")
	}
	return s.update(ctx, func(d *document) error {
		for i, a := range d.Accounts {
			if a.Provider == provider && a.ID == id {
				if name == "" {
					name = credentialName(a.Credential)
				}
				d.Accounts[i].Name = name
				return nil
			}
		}
		key := accountNameKey(provider, id)
		if name == "" {
			if id == DefaultID && d.Names[key] != "" {
				base, err := s.base.Read(ctx, provider)
				if err != nil {
					return err
				}
				if auth.ShareableCredential(base) {
					raw, err := json.Marshal(sharedName{Name: d.Names[key]})
					if err != nil {
						return err
					}
					if d.Removed == nil {
						d.Removed = map[string]string{}
					}
					d.Removed[defaultNamePrefix+provider] = jsonwire.Digest(raw)
				}
			}
			delete(d.Names, key)
		} else {
			if d.Names == nil {
				d.Names = map[string]string{}
			}
			d.Names[key] = name
			if id == DefaultID {
				delete(d.Removed, defaultNamePrefix+provider)
			}
		}
		return nil
	})
}

func (s *Store) Select(ctx context.Context, provider, id string) error {
	return s.update(ctx, func(d *document) error {
		d.resume(provider, id)
		if id == DefaultID {
			credential, err := s.base.Read(ctx, provider)
			if err != nil {
				return err
			}
			if credential == nil {
				return errors.New("account no longer exists")
			}
			delete(d.Active, provider)
			delete(d.Ambient, provider)
			choose(d, provider)
			return nil
		}
		for _, a := range d.Accounts {
			if a.Provider == provider && a.ID == id {
				d.Active[provider] = id
				delete(d.Ambient, provider)
				choose(d, provider)
				return nil
			}
		}
		return errors.New("account no longer exists")
	})
}

func choose(d *document, provider string) {
	if d.Chosen == nil {
		d.Chosen = map[string]int{}
	}
	d.Chosen[provider]++
}

// Deselect returns a provider to its default source, the credential it had
// before any account was chosen, whether or not Orb stores one.
func (s *Store) Deselect(ctx context.Context, provider string) error {
	return s.update(ctx, func(d *document) error {
		delete(d.Active, provider)
		if d.Ambient == nil {
			d.Ambient = map[string]bool{}
		}
		d.Ambient[provider] = true
		d.resume(provider, DefaultID)
		choose(d, provider)
		return nil
	})
}

func (s *Store) Remove(ctx context.Context, provider, id string) error {
	if id == DefaultID {
		return s.base.Delete(ctx, provider)
	}
	return s.update(ctx, func(d *document) error {
		for _, a := range d.Accounts {
			if a.Provider == provider && a.ID == id && auth.ShareableCredential(a.Credential) {
				raw, err := json.Marshal(sharedRecord{Provider: a.Provider, Name: a.Name, Credential: a.Credential})
				if err != nil {
					return err
				}
				if d.Removed == nil {
					d.Removed = map[string]string{}
				}
				d.Removed[a.ID] = jsonwire.Digest(raw)
				break
			}
		}
		d.Accounts = slices.DeleteFunc(d.Accounts, func(a record) bool { return a.Provider == provider && a.ID == id })
		if d.Active[provider] == id {
			delete(d.Active, provider)
		}
		d.resume(provider, id)
		return nil
	})
}

// ActiveID returns the currently active account ID for provider.
func (s *Store) ActiveID(ctx context.Context, provider string) (string, error) {
	d, err := s.load()
	if err != nil {
		return "", err
	}
	return s.activeID(ctx, &d, provider)
}

// Choice is a provider's active account and the count of explicit choices on this device, which
// changes with every choice, the account already active included.
type Choice struct {
	ID    string
	Count int
}

func (s *Store) Choice(ctx context.Context, provider string) (Choice, error) {
	d, err := s.load()
	if err != nil {
		return Choice{}, err
	}
	id, err := s.activeID(ctx, &d, provider)
	return Choice{ID: id, Count: d.Chosen[provider]}, err
}

func (s *Store) activeID(ctx context.Context, d *document, provider string) (string, error) {
	if id := d.Active[provider]; id != "" {
		return id, nil
	}
	if d.Ambient[provider] {
		return DefaultID, nil
	}
	base, err := s.base.Read(ctx, provider)
	if err != nil {
		return "", err
	}
	if base != nil {
		return DefaultID, nil
	}
	for _, a := range d.Accounts {
		if a.Provider == provider {
			return a.ID, nil
		}
	}
	return "", nil
}

// Holds reports whether provider still has the account id, the default one included.
func (s *Store) Holds(ctx context.Context, provider, id string) (bool, error) {
	if id == DefaultID {
		base, err := s.base.Read(ctx, provider)
		return base != nil, err
	}
	d, err := s.load()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(d.Accounts, func(a record) bool { return a.Provider == provider && a.ID == id }), nil
}

func (s *Store) providerAccounts(ctx context.Context, d *document, provider, ambient string) ([]Account, error) {
	base, err := s.base.Read(ctx, provider)
	if err != nil {
		return nil, err
	}
	var list []Account
	if base != nil {
		name := d.Names[provider]
		if name == "" {
			name = credentialName(base)
		}
		list = append(list, Account{
			ID:       DefaultID,
			Provider: provider,
			Name:     name,
			Type:     base.Type,
			Active:   d.Active[provider] == "",
			Pause:    d.pause(provider, DefaultID),
		})
	} else if ambient != "" && !slices.ContainsFunc(d.Accounts, func(a record) bool {
		if a.Provider != provider || !strings.EqualFold(extraString(a.Credential, "email"), ambient) {
			return false
		}
		// The same subscription through a sign-in that no longer works leaves the ambient one its turn.
		paused := d.pause(provider, a.ID)
		return paused == nil || paused.Reason != PauseRefused
	}) {
		list = append(list, Account{ID: DefaultID, Provider: provider, Name: ambient, Type: auth.CredentialOAuth, Active: d.Active[provider] == "", Pause: d.pause(provider, DefaultID)})
	}
	for _, a := range d.Accounts {
		if a.Provider == provider {
			list = append(list, Account{
				ID:       a.ID,
				Provider: a.Provider,
				Name:     a.Name,
				Type:     a.Credential.Type,
				Active:   d.Active[provider] == a.ID,
				Pause:    d.pause(provider, a.ID),
			})
		}
	}
	numberUnnamed(list)
	return list, nil
}

// NextAccount advances the local round-robin cursor for provider and returns
// the chosen account. When fewer than two accounts exist for provider, it
// returns (Account{}, false, nil) without writing to the accounts document. Paused accounts miss
// their turn; when all are, the one due first takes it.
//
// ambient is the email of a login the provider's default source holds outside Orb, such as the
// user's own Claude Code sign-in, or "". With no default credential stored, that login takes
// the default account's turn unless a stored account signed in with the same email.
func (s *Store) NextAccount(ctx context.Context, provider, ambient string) (Account, bool, error) {
	d, err := s.load()
	if err != nil {
		return Account{}, false, err
	}
	list, err := s.providerAccounts(ctx, &d, provider, ambient)
	if err != nil {
		return Account{}, false, err
	}
	if len(list) < 2 {
		return Account{}, false, nil
	}
	var chosen Account
	var rotated bool
	err = s.update(ctx, func(d *document) error {
		list, err := s.providerAccounts(ctx, d, provider, ambient)
		if err != nil {
			return err
		}
		if len(list) < 2 {
			rotated = false
			return nil
		}
		idx := d.Rotation[provider] % len(list)
		if idx < 0 {
			idx = 0
		}
		first := idx
		for i := range list {
			at := (idx + i) % len(list)
			if list[at].Pause == nil {
				first = at
				break
			}
			if list[first].Pause != nil && list[at].Pause.Until.Before(list[first].Pause.Until) {
				first = at
			}
		}
		idx = first
		chosen = list[idx]
		rotated = true
		if d.Rotation == nil {
			d.Rotation = map[string]int{}
		}
		d.Rotation[provider] = (idx + 1) % len(list)
		return nil
	})
	if err != nil {
		return Account{}, false, err
	}
	return chosen, rotated, nil
}

// ForProvider pins account identity across read/refresh/write. Switching the
// active account cannot redirect an in-flight OAuth refresh into another one.
func (s *Store) ForProvider(ctx context.Context, provider string) (auth.CredentialStore, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	if id := d.Active[provider]; id != "" {
		return s.View(provider, id), nil
	}
	if d.Ambient[provider] {
		return s.base, nil
	}
	base, err := s.base.Read(ctx, provider)
	if err != nil {
		return nil, err
	}
	if base != nil {
		return s.base, nil
	}
	for _, a := range d.Accounts {
		if a.Provider == provider {
			return s.View(provider, a.ID), nil
		}
	}
	return s.base, nil
}

func (s *Store) View(provider, id string) auth.CredentialStore {
	if id == DefaultID {
		return s.base
	}
	return &accountView{store: s, provider: provider, id: id}
}

func (s *Store) Read(ctx context.Context, provider string) (*auth.Credential, error) {
	bound, err := s.ForProvider(ctx, provider)
	if err != nil {
		return nil, err
	}
	return bound.Read(ctx, provider)
}
func (s *Store) Modify(ctx context.Context, provider string, fn auth.ModifyFunc) (*auth.Credential, error) {
	bound, err := s.ForProvider(ctx, provider)
	if err != nil {
		return nil, err
	}
	return bound.Modify(ctx, provider, fn)
}
func (s *Store) Delete(ctx context.Context, provider string) error {
	bound, err := s.ForProvider(ctx, provider)
	if err != nil {
		return err
	}
	return bound.Delete(ctx, provider)
}
func (s *Store) List(ctx context.Context) ([]auth.CredentialInfo, error) {
	rows, err := s.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]auth.CredentialInfo, 0, len(rows))
	for _, a := range rows {
		if a.Active {
			result = append(result, auth.CredentialInfo{ProviderID: a.Provider, Type: a.Type})
		}
	}
	return result, nil
}

type accountView struct {
	store        *Store
	provider, id string
}

func (v *accountView) Read(ctx context.Context, provider string) (*auth.Credential, error) {
	if provider != v.provider {
		return nil, errors.New("account provider mismatch")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d, err := v.store.load()
	if err != nil {
		return nil, err
	}
	for _, a := range d.Accounts {
		if a.ID == v.id && a.Provider == provider {
			return a.Credential.Clone(), nil
		}
	}
	return nil, errors.New("account no longer exists")
}
func (v *accountView) List(ctx context.Context) ([]auth.CredentialInfo, error) {
	a, err := v.Read(ctx, v.provider)
	if err != nil {
		return nil, err
	}
	return []auth.CredentialInfo{{ProviderID: v.provider, Type: a.Type}}, nil
}
func (v *accountView) Modify(ctx context.Context, provider string, fn auth.ModifyFunc) (*auth.Credential, error) {
	if provider != v.provider {
		return nil, errors.New("account provider mismatch")
	}
	var result *auth.Credential
	err := v.store.update(ctx, func(d *document) error {
		for i, a := range d.Accounts {
			if a.ID == v.id && a.Provider == provider {
				next, err := fn(a.Credential.Clone())
				if err != nil {
					return err
				}
				if next != nil {
					// A name the account took from its credential follows it, so a login that
					// learns its email on refresh is named by it.
					if name := credentialName(next); a.Name == credentialName(a.Credential) && len(name) <= 128 {
						d.Accounts[i].Name = name
					}
					d.Accounts[i].Credential = next.Clone()
				}
				result = d.Accounts[i].Credential.Clone()
				return nil
			}
		}
		return errors.New("account no longer exists")
	})
	return result, err
}
func (v *accountView) Delete(ctx context.Context, provider string) error {
	if provider != v.provider {
		return errors.New("account provider mismatch")
	}
	return v.store.Remove(ctx, provider, v.id)
}

func credentialClaims(c *auth.Credential) map[string]any {
	if c == nil {
		return nil
	}
	parts := strings.Split(c.Access, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]any
	_ = json.Unmarshal(raw, &claims)
	return claims
}

// unnamed is what an account is called when neither the user nor its credential names it.
const unnamed = "Default"

func credentialName(c *auth.Credential) string {
	claims := credentialClaims(c)
	if email, ok := claims["email"].(string); ok && email != "" {
		return email
	}
	if profile, ok := claims["https://api.openai.com/profile"].(map[string]any); ok {
		if email, ok := profile["email"].(string); ok && email != "" {
			return email
		}
	}
	// A credential held by another program names itself; an opaque token (a Claude login) is
	// named by the account its login recorded.
	for _, name := range []string{"label", "email", "organizationName"} {
		if value := extraString(c, name); value != "" {
			return value
		}
	}
	return unnamed
}

func extraString(c *auth.Credential, name string) string {
	var value string
	if c != nil {
		_ = json.Unmarshal(c.Extra[name], &value)
	}
	return value
}

// loginIdentity is the account and organization an opaque OAuth token (a Claude login) signed in
// as, or "" when its login recorded none. A login Claude Code keeps in a directory is its email.
func loginIdentity(c *auth.Credential) string {
	if extraString(c, "claudeConfigDir") != "" {
		return strings.ToLower(extraString(c, "email"))
	}
	account := extraString(c, "accountUuid")
	if account == "" {
		return ""
	}
	return account + "\x00" + extraString(c, "organizationUuid")
}

// Identified reports whether an OAuth login names the account it signed in as (the account a
// Claude login recorded, a token's subject), so the same account signing in again is recognized.
func Identified(c *auth.Credential) bool {
	return c != nil && c.Type == auth.CredentialOAuth && (loginIdentity(c) != "" || credentialClaims(c)["sub"] != nil)
}

func sameCredential(a, b *auth.Credential) bool {
	if a.Type != b.Type {
		return false
	}
	if a.Type == auth.CredentialAPIKey {
		return reflect.DeepEqual(a.Key, b.Key) && reflect.DeepEqual(a.Env, b.Env)
	}
	if a.Refresh != "" && a.Refresh == b.Refresh {
		return true
	}
	if identity := loginIdentity(a); identity != "" && identity == loginIdentity(b) {
		return true
	}
	ac, bc := credentialClaims(a), credentialClaims(b)
	aa, _ := ac["https://api.openai.com/auth"].(map[string]any)
	ba, _ := bc["https://api.openai.com/auth"].(map[string]any)
	return ac["sub"] != nil && reflect.DeepEqual(ac["sub"], bc["sub"]) && reflect.DeepEqual(aa["chatgpt_account_id"], ba["chatgpt_account_id"])
}
