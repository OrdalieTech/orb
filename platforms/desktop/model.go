package main

// What `orb app` (mitosis/view) sends, as the app draws it; mitosis/view's Go types name each field.
// The app declares them itself, as the Android and iOS apps do: importing mitosis/view would link
// the whole runtime into a program that only draws.

type State struct {
	Self       string       `json:"self"`
	Up         bool         `json:"up"`
	Tabs       []Tab        `json:"tabs"`
	Claim      *Claim       `json:"claim"`
	Invitation *Invitation  `json:"invitation"`
	Joining    string       `json:"joining"`
	Launching  string       `json:"launching"`
	Login      *Login       `json:"login"`
	Acting     bool         `json:"acting"`
	Summary    string       `json:"summary"`
	Latest     string       `json:"latest"`
	Commands   []Command    `json:"commands"`
	Actions    []ActionSpec `json:"actions"`
	Prefs      ClientPrefs  `json:"prefs"`
}

type Tab struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Peer          string    `json:"peer"`
	Where         string    `json:"where"`
	Remote        bool      `json:"remote"`
	CWD           string    `json:"cwd"`
	Busy          bool      `json:"busy"`
	Acting        bool      `json:"acting"`
	Online        bool      `json:"online"`
	Asleep        bool      `json:"asleep"`
	Loaded        bool      `json:"loaded"`
	Sync          string    `json:"sync"`
	Earlier       bool      `json:"earlier"`
	Streaming     bool      `json:"streaming"`
	Status        string    `json:"status"`
	Model         string    `json:"model"`
	Thinking      string    `json:"thinking"`
	Levels        []string  `json:"levels"`
	Context       float64   `json:"context"`
	Tokens        int64     `json:"tokens"`
	ContextWindow int64     `json:"context_window"`
	Cost          float64   `json:"cost"`
	Usage         *Usage    `json:"usage"`
	Ask           *Ask      `json:"ask"`
	Slots         []Slot    `json:"slots"`
	Processes     []Process `json:"processes"`
	Unread        int       `json:"unread"`
	Commands      []Command `json:"commands"`
	Models        []string  `json:"models"`
}

type Process struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Verb   string `json:"verb"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
	State  string `json:"state,omitempty"`
}

type ActionSpec struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	Title     string   `json:"title"`
	KeysMac   []string `json:"keys_mac,omitempty"`
	KeysOther []string `json:"keys_other,omitempty"`
	KeysWeb   []string `json:"keys_web,omitempty"`
}

type ClientPrefs struct {
	Theme          string   `json:"theme,omitempty"`
	FontScale      float64  `json:"font_scale,omitempty"`
	AutoUpdate     *bool    `json:"auto_update,omitempty"`
	UnfocusedDim   *float64 `json:"unfocused_dim,omitempty"`
	HiddenPeers    []string `json:"hidden_peers,omitempty"`
	DismissedVer   string   `json:"dismissed_ver,omitempty"`
	DismissedUntil int64    `json:"dismissed_until,omitempty"`
	NavMode        string   `json:"nav_mode,omitempty"`
	SidebarSide    string   `json:"sidebar_side,omitempty"`
	SidebarWidth   int      `json:"sidebar_width,omitempty"`
	SidebarRecent  *bool    `json:"sidebar_recent,omitempty"`
}

type Usage struct {
	Plan    string   `json:"plan"`
	At      int64    `json:"at"`
	Windows []Window `json:"windows"`
}

type Window struct {
	Name   string  `json:"name"`
	Left   float64 `json:"left"`
	Resets int64   `json:"resets"`
}

type Ask struct {
	ID      string   `json:"id"`
	Owner   string   `json:"owner"`
	Title   string   `json:"title"`
	Message string   `json:"message"`
	Choices []string `json:"choices"`
	Free    bool     `json:"free"`
	Multi   bool     `json:"multi"`
}

type Slot struct {
	Key   string   `json:"key"`
	Lines []string `json:"lines"`
	Alarm bool     `json:"alarm"`
}

type Command struct {
	Name string `json:"name"`
	Hint string `json:"hint"`
	Now  bool   `json:"now"`
}

type Claim struct {
	Claimant string `json:"claimant"`
}

type Invitation struct {
	Code          string `json:"code"`
	Expires       int64  `json:"expires"`
	BrowserCode   string `json:"browser_code,omitempty"`
	BrowserURL    string `json:"browser_url,omitempty"`
	BrowserRemote bool   `json:"browser_remote,omitempty"`
}

type Login struct {
	Machine      string  `json:"machine"`
	Provider     string  `json:"provider"`
	State        string  `json:"state"` // starting · browser · code · asking · done · failed
	URL          string  `json:"url"`
	Instructions string  `json:"instructions"`
	Code         string  `json:"code"`
	Detail       string  `json:"detail"`
	Prompt       *Prompt `json:"prompt"`
	AllowEmpty   bool    `json:"allow_empty,omitempty"`
}

type Prompt struct {
	Kind        string   `json:"kind"`
	Message     string   `json:"message"`
	Placeholder string   `json:"placeholder"`
	Options     []Option `json:"options"`
	AllowEmpty  bool     `json:"allow_empty,omitempty"`
}

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Home struct {
	Machines []Machine `json:"machines"`
	Entries  []Entry   `json:"entries"`
}

type Machine struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Self      bool      `json:"self"`
	Connected bool      `json:"connected"`
	Reading   bool      `json:"reading"`
	Stale     bool      `json:"stale"`
	Outdated  bool      `json:"outdated"`
	Version   string    `json:"version"`
	Launch    bool      `json:"launch"`
	Hue       int       `json:"hue"`
	Running   []Running `json:"running"`
	Folders   []Folder  `json:"folders"`
}

type Running struct {
	Instance string `json:"instance"`
	Label    string `json:"label"`
	Busy     bool   `json:"busy"`
	Open     bool   `json:"open"`
}

// Dirs is a folder of a machine and the folders in it, as host.dirs lists them.
type Dirs struct {
	Path   string `json:"path"`
	Parent string `json:"parent"`
	Dirs   []struct {
		Name string `json:"name"`
		Git  bool   `json:"git"`
	} `json:"dirs"`
}

type Folder struct {
	CWD      string `json:"cwd"`
	Threads  int    `json:"threads"`
	Modified int64  `json:"modified"`
	Live     bool   `json:"live"`
}

type Entry struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Machine   string `json:"machine"`
	CWD       string `json:"cwd"`
	Modified  int64  `json:"modified"`
	Live      bool   `json:"live"`
	Asks      bool   `json:"asks"`
	Open      bool   `json:"open"`
	Tab       string `json:"tab"`
	Unstored  bool   `json:"unstored"`
	Deletable bool   `json:"deletable"`
}

type Child struct {
	Agent  string `json:"agent"`
	Prompt string `json:"prompt"`
	Step   string `json:"step,omitempty"`
	State  string `json:"state,omitempty"`
	Error  bool   `json:"error,omitempty"`
}

type Exchange struct {
	Dir      string  `json:"dir"`
	Scope    string  `json:"scope"`
	Who      string  `json:"who"`
	Peer     string  `json:"peer"`
	Session  string  `json:"session"`
	Text     string  `json:"text"`
	Status   string  `json:"status"`
	Reply    string  `json:"reply"`
	Steps    string  `json:"steps"`
	Live     bool    `json:"live"`
	Failed   bool    `json:"failed"`
	Children []Child `json:"children,omitempty"`
}

type Row struct {
	patch    int       // local suffix revision, never part of the wire format
	Key      string    `json:"k"`
	Kind     string    `json:"kind"` // you · md · run · peer · note
	Text     string    `json:"text"`
	Via      string    `json:"via"`
	Alarm    bool      `json:"alarm"`
	Images   []string  `json:"images"`
	Block    *Block    `json:"block"`
	Exchange *Exchange `json:"exchange"`
	Live     bool      `json:"live"`
	What     string    `json:"what"`
	Now      string    `json:"now"`
	Failed   int       `json:"failed"`
	Actions  []Action  `json:"actions"`
	EntryID  string    `json:"entry_id,omitempty"`
	Branch   int       `json:"branch,omitempty"`
	Branches []string  `json:"branches,omitempty"`
}

// FSList is what `fs.list` returns for a directory on a machine or the Mitosis shared pack.
type FSList struct {
	Path    string    `json:"path"`
	Parent  string    `json:"parent"`
	Entries []FSEntry `json:"entries"`
}

type FSEntry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Git     bool   `json:"git"`
}

// FSRead is what `fs.read` returns for a file on a machine or the Mitosis shared pack.
type FSRead struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Binary  bool   `json:"binary"`
	MIME    string `json:"mime"`
	Content string `json:"content"`
}

// FSWrite is what `fs.write` returns on success.
type FSWrite struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

// FSFindResult is what `fs.find` returns for a fuzzy file search.
type FSFindResult struct {
	Root    string        `json:"root"`
	Matches []FSFindMatch `json:"matches"`
}

type FSFindMatch struct {
	Path    string `json:"path"`
	Rel     string `json:"rel"`
	Name    string `json:"name"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

type Action struct {
	Key    string `json:"k"`
	Verb   string `json:"verb"`
	Target string `json:"target"`
	Result string `json:"result"`
	Live   bool   `json:"live"`
	Failed bool   `json:"failed"`
}

type Block struct {
	Type   string     `json:"type"` // p · h · li · quote · code · art · table · image · rule
	Level  int        `json:"level"`
	Mark   string     `json:"mark"`
	Depth  int        `json:"depth"`
	Spans  []Span     `json:"spans"`
	Lang   string     `json:"lang"`
	Text   string     `json:"text"`
	Src    string     `json:"src,omitempty"`
	Blocks []Block    `json:"blocks"`
	Rows   [][][]Span `json:"rows"`
}

type Span struct {
	Text   string `json:"t"`
	Bold   bool   `json:"b"`
	Italic bool   `json:"i"`
	Code   bool   `json:"c"`
	Strike bool   `json:"s"`
	Href   string `json:"h"`
}

type Provider struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Methods []Method `json:"methods"`
	Models  int      `json:"models"`
	Ready   bool     `json:"ready"`
	Holds   string   `json:"holds"`
	Status  string   `json:"status"`
	Source  string   `json:"source"`
}

type Method struct {
	Auth    string `json:"auth"` // oauth · api_key
	Label   string `json:"label"`
	About   string `json:"about"`
	Account bool   `json:"account"`
}

type Account struct {
	Provider     string   `json:"provider"`
	ProviderName string   `json:"provider_name"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Active       bool     `json:"active"`
	Plan         string   `json:"plan"`
	Windows      []Window `json:"windows"`
}

// Plugin is a machine's plugin as `orb plugins list --json` lists it.
type Plugin struct {
	Name    string   `json:"name"`
	On      bool     `json:"on"`
	About   string   `json:"about"`
	Choices []Choice `json:"choices"`
}

// Choice is a plugin setting that takes one of a few values.
type Choice struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
	Value  string   `json:"value"`
}

type Completion struct {
	Text   string `json:"text"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// SpreadInfo is what `spread.info` returns: discovered SSH config hosts and local LLM clients.
type SpreadInfo struct {
	Machine     string           `json:"machine"`
	MachineName string           `json:"machine_name"`
	SSHHosts    []SSHHost        `json:"ssh_hosts"`
	Clients     []DetectedClient `json:"clients"`
}

type SSHHost struct {
	Alias    string `json:"alias"`
	Hostname string `json:"hostname"`
	User     string `json:"user"`
	Port     int    `json:"port"` // a number, as the host sends it
}

type DetectedClient struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Found bool   `json:"found"`
}

type SpreadSSHResult struct {
	OK     bool   `json:"ok"`
	Target string `json:"target"`
	Output string `json:"output"`
}
