package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/internal/qr"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/platforms/native/mitosis/daemon"
	transport "github.com/OrdalieTech/orb/platforms/native/tailcat"
)

// runMitosisPair is `orb mitosis`: a code (and, on a terminal, a QR code a phone photographs),
// then one yes for the exact fingerprint that claimed it, and the device joins this Orb's sync
// group, which this Orb owns if it is in none. Nothing is trusted before the yes; with auto (an
// agent running it, say) the first device to claim the code gets it.
//
// With browser, the code is for a tab at browserPage: this Mitosis listens for it from now on,
// and serves the tab's requests its browser refuses (host.fetch).
func runMitosisPair(ctx context.Context, profile string, auto, browser bool, streams cliStreams) int {
	client, err := startedMitosisAdmin(ctx, profile)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	defer func() { _ = client.Close() }()
	var inv mitosis.Invitation
	if err = client.Call(ctx, "invite", map[string]any{"grants": []mitosis.Grant{mitosis.FullGrant("")}}, &inv); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	if browser {
		var web struct {
			Locator string `json:"locator"`
		}
		if err = client.Call(ctx, "browser", struct{}{}, &web); err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		inv.Locator = web.Locator
	}
	// Interrupted, the invitation is withdrawn: its full code, printed below, must not stay usable.
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	defer func() {
		done, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = client.Call(done, "uninvite", map[string]string{"invitation_id": inv.ID}, nil) // an approved one stays
	}()
	code := mitosis.InvitationCode(inv)
	if browser {
		// The code rides after #join=, which a browser never sends to the page's server.
		link := browserPage + "#join=" + code
		if q, err := qr.Encode([]byte(link)); err == nil {
			f, _ := streams.Stdout.(*os.File)
			if cols, rows, err := term.GetSize(int(f.Fd())); err == nil && cols >= len(q)+2 && rows >= (len(q)+3)/2+8 {
				_, _ = fmt.Fprint(streams.Stdout, q.Terminal())
			}
		}
		if strings.HasPrefix(inv.Locator, "wss://") {
			_, _ = fmt.Fprintf(streams.Stdout, "\nScan the QR code with your iPhone/mobile camera or open in any browser:\n%s\n\nThis Orb   %s\nExpires in 10 minutes · Ctrl-C cancels\n", link, inv.PeerID)
		} else {
			_, _ = fmt.Fprintf(streams.Stdout, "\nOpen in a browser on this machine:\n%s\nTip: run `orb mitosis start --web-url wss://…` to pair from a remote phone.\n\nThis Orb   %s\nExpires in 10 minutes · Ctrl-C cancels\n", link, inv.PeerID)
		}
		if streams.StdoutTTY {
			agent.OpenBrowser(link)
		}
	} else {
		// The code, fingerprint and expiry below must stay on screen: the QR shows only on a terminal
		// it fits.
		scan := ""
		if q, err := qr.Encode([]byte(code)); err == nil {
			f, _ := streams.Stdout.(*os.File)
			if cols, rows, err := term.GetSize(int(f.Fd())); err == nil && cols >= len(q)+2 && rows >= (len(q)+3)/2+8 {
				_, _ = fmt.Fprint(streams.Stdout, q.Terminal())
				scan = "scan the QR code or "
			}
		}
		// A short code for a terminal, when the relay can carry it; apps take the full one.
		join := code
		if short, stop, err := offerShortCode(ctx, code); err == nil {
			defer stop()
			join = short
			_, _ = fmt.Fprintf(streams.Stdout, "\nIn an app, %spaste:\n%s\n", scan, code)
		}
		_, _ = fmt.Fprintf(streams.Stdout, "\nOn the other machine run:\n  orb mitosis join %s\n\nThis Orb   %s\nExpires in 10 minutes · Ctrl-C cancels\n", join, inv.PeerID)
	}
	claimed, err := pollMitosisPairing(ctx, inv.Expires, func(ctx context.Context) (mitosis.Invitation, bool, error) {
		var status mitosisSettingsStatus
		if err := client.Call(ctx, "status", struct{}{}, &status); err != nil {
			return mitosis.Invitation{}, false, err
		}
		for _, i := range status.Pending {
			if i.ID == inv.ID {
				return i, i.Claimant != "", nil
			}
		}
		return mitosis.Invitation{}, false, errors.New("invitation expired; run orb mitosis again")
	})
	if err != nil && ctx.Err() != nil {
		_, _ = fmt.Fprintln(streams.Stderr, "Cancelled; the invitation is withdrawn.")
		return 130
	} else if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	if auto {
		_, _ = fmt.Fprintf(streams.Stdout, "\n%s claimed the code and joins unchecked (--yes); orb mitosis block %s cuts it off.\n", claimed.Claimant, claimed.Claimant)
	} else if _, _ = fmt.Fprintf(streams.Stdout, "\n%s\nis the fingerprint the other machine shows? It gets this Orb's conversations, logins and memory. [y/N] ", claimed.Claimant); !yes(bufio.NewReader(io.LimitReader(streams.Stdin, 256))) {
		_, _ = fmt.Fprintln(streams.Stdout, "Not paired.")
		return 1
	}
	if err = client.Call(ctx, "approve", map[string]string{"invitation_id": claimed.ID, "claimant": claimed.Claimant}, nil); err != nil {
		if mitosis.Code(err) == "identity_conflict" {
			err = errors.New("two devices used this code, so someone else saw it: not paired.\nRun orb mitosis again where only you can see the code")
		}
		return reportCLIError(streams.Stderr, err)
	}
	shareOrbsOnMitosis(ctx, profile)
	return reportInSync(ctx, client, streams, claimed.Claimant, client.Call(ctx, "sync", map[string]string{"add": claimed.Claimant}, nil))
}

const browserPage = "https://ordalietech.github.io/orb/"

// reportInSync waits up to a minute for this Orb and peer to share the sync group, then says so
// in one line. added is how adding peer to the group went, nil from the device that joins.
func reportInSync(ctx context.Context, client *protocol.Conn, streams cliStreams, peer string, added error) int {
	if mitosis.Code(added) == "unauthorized" {
		_, _ = fmt.Fprintln(streams.Stdout, "Paired. This Orb is a member of a sync group: run orb mitosis on one of its owners to share logins and memory too.")
		return 0
	} else if added != nil {
		return reportCLIError(streams.Stderr, added)
	}
	var group struct {
		Self    string            `json:"self"`
		Members []string          `json:"members"`
		Names   map[string]string `json:"names"`
		InSync  bool              `json:"in_sync"`
	}
	// Ctrl-C ends the wait, not the pairing, which is done.
	for end := time.Now().Add(time.Minute); time.Now().Before(end) && ctx.Err() == nil; {
		err := client.Call(ctx, "sync", struct{}{}, &group)
		if _, published := group.Names[peer]; err == nil && group.InSync && slices.Contains(group.Members, peer) && published {
			name := func(p string) string { return cmp.Or(group.Names[p], "a device") }
			_, _ = fmt.Fprintf(streams.Stdout, "%s and %s (%s) in sync, %d devices.\n", name(group.Self), name(peer), peer, len(group.Members))
			return 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	_, _ = fmt.Fprintln(streams.Stdout, "Paired. Logins and memory follow once both devices are online.")
	return 0
}

// yes reads one answer line; anything but y or yes is no.
func yes(in *bufio.Reader) bool {
	line, _ := in.ReadString('\n')
	return slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(line)))
}

// runMitosisJoin claims an invitation, waits for the inviter's yes, then trusts it back and, if
// this Orb is in no sync group yet, follows the inviter's. Typing the code is the yes here: the
// inviter is the one that checks a fingerprint.
func runMitosisJoin(ctx context.Context, profile string, args []string, streams cliStreams) int {
	if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) {
		return reportCLIError(streams.Stderr, errors.New("join takes the code alone: orb mitosis join <code>"))
	}
	text := strings.Join(args, "")
	if text == "" {
		raw, err := io.ReadAll(io.LimitReader(streams.Stdin, protocol.MaxFrame+1))
		if err != nil {
			return reportCLIError(streams.Stderr, err)
		}
		text = string(raw)
	}
	// Mitosis starts before the code is read: a short code serves one fetch, so a daemon that
	// cannot start must not burn it.
	client, err := startedMitosisAdmin(ctx, profile)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	defer func() { _ = client.Close() }()
	inv, err := parseMitosisCode(ctx, text)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	var status mitosisSettingsStatus
	if err = client.Call(ctx, "status", struct{}{}, &status); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	if err = client.Call(ctx, "join", inv, nil); err != nil {
		switch mitosis.Code(err) {
		case "identity_conflict":
			err = errors.New("another device already used this code: ask for a new one")
		case "unauthorized": // withdrawn, or expired by the inviter's clock
			err = errors.New("the other machine no longer offers this code: ask for a new one")
		}
		return reportCLIError(streams.Stderr, err)
	}
	_, _ = fmt.Fprintf(streams.Stdout, "This Orb   %s\nConfirm this fingerprint on the other machine.\n", status.PeerID)
	_, err = pollMitosisPairing(ctx, inv.Expires, func(ctx context.Context) (mitosis.Invitation, bool, error) {
		var i mitosis.Invitation
		err := client.Call(ctx, "remote", map[string]any{"peer_id": inv.PeerID, "method": "pair.status", "params": map[string]string{"invitation_id": inv.ID}}, &i)
		if mitosis.Code(err) == "not_found" {
			// The inviter withdrew the code: its owner said no or cancelled, another device used it
			// too, or it expired there.
			err = errors.New("the other machine did not pair with this one: ask it for a new code")
		}
		return i, i.Status == "approved", err
	})
	if err == nil {
		err = trustMitosisPeer(ctx, client, profile, inv.PeerID, false)
	}
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	var group struct {
		Members []string `json:"members"`
		Owners  []string `json:"owners"`
		InSync  bool     `json:"in_sync"`
	}
	if err = client.Call(ctx, "sync", struct{}{}, &group); mitosis.Code(err) == "not_found" {
		err = client.Call(ctx, "sync", map[string]string{"join": inv.PeerID}, &group)
	} else if len(group.Members) > 0 && !slices.Contains(group.Members, inv.PeerID) {
		_, _ = fmt.Fprintln(streams.Stdout, "Paired. This Orb keeps its sync group: orb mitosis sync remove <its own peer-id> leaves it.")
		return 0
	}
	if mitosis.Code(err) == "unavailable" {
		err = nil // the group's vault is on its way
	}
	// Only an owner adds a device to its group: a member that showed the code cannot, so waiting
	// for the group's logins and memory would wait for nothing.
	if err == nil && len(group.Owners) > 0 && !slices.Contains(group.Owners, inv.PeerID) && !group.InSync {
		_, _ = fmt.Fprintln(streams.Stdout, "Paired. The other machine is a member of a sync group: run orb mitosis on one of its owners to share logins and memory too.")
		return 0
	}
	return reportInSync(ctx, client, streams, inv.PeerID, err)
}

// offerShortCode is transport.Offer, which tests replace to stay off the network.
var offerShortCode = transport.Offer

// parseMitosisCode reads a short code, fetching the invitation it offers, or a full invitation.
func parseMitosisCode(ctx context.Context, text string) (mitosis.Invitation, error) {
	if full, short, err := transport.Fetch(ctx, text); short && err != nil {
		return mitosis.Invitation{}, err
	} else if short {
		text = full
	}
	return mitosis.ParseInvitation(text)
}

// shareOrbsOnMitosis turns the mitosis plugin on once this machine pairs, unless its owner set it
// either way: a paired machine is one whose Orbs its owner means to reach from the others, the
// Orbs opened in a terminal there included. Only for the profile the plugin attaches to: pairing
// another profile must not start a second, unpaired Mitosis behind every later Orb.
func shareOrbsOnMitosis(ctx context.Context, profile string) {
	setMitosisPlugin(ctx, profile, false)
}

// enableMitosisPlugin turns the mitosis plugin on for the personal profile after explicit CLI
// activation (`orb mitosis start`, `orb mitosis service install`).
func enableMitosisPlugin(ctx context.Context, profile string) {
	setMitosisPlugin(ctx, profile, true)
}

func setMitosisPlugin(ctx context.Context, profile string, force bool) {
	if profile != "personal" {
		return
	}
	cwd, agentDir, err := packageCommandDirs()
	if err != nil {
		return
	}
	settings, _, err := createCommandSettingsManager(ctx, cwd, agentDir, nil, false)
	if err != nil {
		return
	}
	if _, set := settings.GetPlugins()["mitosis"]; force || !set {
		settings.SetPluginEnabled("mitosis", true)
		_ = settings.DrainErrors()
	}
}

func startedMitosisAdmin(ctx context.Context, profile string) (*protocol.Conn, error) {
	if err := startMitosis(ctx, profile, true); err != nil {
		return nil, err
	}
	return mitosisAdmin(ctx, profile)
}

// pollMitosisPairing checks once a second until done reports true or the invitation expires.
func pollMitosisPairing(ctx context.Context, expires int64, poll func(context.Context) (mitosis.Invitation, bool, error)) (mitosis.Invitation, error) {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(expires, 0))
	defer cancel()
	for {
		i, done, err := poll(ctx)
		if done || err != nil {
			return i, err
		}
		select {
		case <-ctx.Done():
			return mitosis.Invitation{}, errors.New("invitation expired; run orb mitosis again")
		case <-time.After(time.Second):
		}
	}
}

// runMitosisSpread is `orb mitosis spread <ssh-target...>`: mints an invitation,
// bootstraps Orb and runs `orb mitosis join` on the target over SSH, and auto-approves
// the claim as soon as it arrives.
func runMitosisSpread(ctx context.Context, profile string, args []string, streams cliStreams) int {
	rawTarget := strings.TrimSpace(strings.Join(args, " "))
	_, target, err := daemon.ParseSSHTarget(rawTarget)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	client, err := startedMitosisAdmin(ctx, profile)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	defer func() { _ = client.Close() }()
	var status mitosisSettingsStatus
	if err = client.Call(ctx, "status", struct{}{}, &status); err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	_, _ = fmt.Fprintf(streams.Stdout, "Spreading Orb to %s over SSH…\n", target)
	peer, addedErr, err := spreadMitosisOverSSH(ctx, client, profile, status.PeerID, rawTarget)
	if err != nil {
		return reportCLIError(streams.Stderr, err)
	}
	if peer == "" {
		_, _ = fmt.Fprintf(streams.Stdout, "Orb bootstrapped on %s.\n", target)
		return 0
	}
	return reportInSync(ctx, client, streams, peer, addedErr)
}

// spreadMitosisOverSSH mints an invitation, runs host.spread.ssh on selfPeerID, and
// auto-approves the remote host's claim while SSH is running.
func spreadMitosisOverSSH(ctx context.Context, client *protocol.Conn, profile, selfPeerID, rawTarget string) (string, error, error) {
	if _, _, err := daemon.ParseSSHTarget(rawTarget); err != nil {
		return "", nil, err
	}
	var inv mitosis.Invitation
	if err := client.Call(ctx, "invite", map[string]any{"grants": []mitosis.Grant{mitosis.FullGrant("")}}, &inv); err != nil {
		return "", nil, err
	}
	defer func() {
		done, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = client.Call(done, "uninvite", map[string]string{"invitation_id": inv.ID}, nil)
	}()

	approveCtx, stopApprove := context.WithCancel(ctx)
	defer stopApprove()
	type approval struct {
		peer  string
		added error
		err   error
	}
	approvedCh := make(chan approval, 1)
	go func() {
		claimed, err := pollMitosisPairing(approveCtx, inv.Expires, func(pctx context.Context) (mitosis.Invitation, bool, error) {
			var st mitosisSettingsStatus
			if err := client.Call(pctx, "status", struct{}{}, &st); err != nil {
				return mitosis.Invitation{}, false, err
			}
			for _, i := range st.Pending {
				if i.ID == inv.ID {
					return i, i.Claimant != "", nil
				}
			}
			return mitosis.Invitation{}, false, errors.New("invitation expired")
		})
		if err != nil {
			approvedCh <- approval{err: err}
			return
		}
		if err := client.Call(approveCtx, "approve", map[string]string{"invitation_id": claimed.ID, "claimant": claimed.Claimant}, nil); err != nil {
			approvedCh <- approval{err: err}
			return
		}
		shareOrbsOnMitosis(approveCtx, profile)
		addedErr := client.Call(approveCtx, "sync", map[string]string{"add": claimed.Claimant}, nil)
		approvedCh <- approval{peer: claimed.Claimant, added: addedErr}
	}()

	var res struct {
		OK     bool   `json:"ok"`
		Target string `json:"target"`
		Output string `json:"output"`
	}
	sshErr := client.Call(ctx, "remote", map[string]any{
		"peer_id": selfPeerID,
		"method":  "host.spread.ssh",
		"params": map[string]string{
			"target": rawTarget,
			"code":   mitosis.InvitationCode(inv),
		},
	}, &res)
	if sshErr != nil {
		stopApprove()
		return "", nil, sshErr
	}
	select {
	case ap := <-approvedCh:
		if ap.err != nil {
			return "", nil, ap.err
		}
		return ap.peer, ap.added, nil
	case <-time.After(10 * time.Second):
		stopApprove()
		return "", nil, nil
	case <-ctx.Done():
		stopApprove()
		return "", nil, ctx.Err()
	}
}
