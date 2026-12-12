// Package view turns the collector's state into the two views: versioned JSON
// for an agent and console text for a person.
package view

import (
	"time"

	"github.com/neoromantic/ai-usage/internal/collect"
	"github.com/neoromantic/ai-usage/internal/cost"
	"github.com/neoromantic/ai-usage/internal/snapshot"
	"github.com/neoromantic/ai-usage/internal/state"
	"github.com/neoromantic/ai-usage/internal/team"
)

// SchemaVersion is the agent JSON contract. A field may change meaning only
// with a new version.
const SchemaVersion = 4

const (
	// StaleAfter marks a quota reading as old in both views.
	StaleAfter = 6 * time.Hour
	// BehindAfter marks an old device that has run its release for longer
	// than updating takes without updating itself: v0.2.0 checks for a
	// release every 6 hours, and the next run is the update.
	BehindAfter = 7 * time.Hour
	// IdleAfter marks a subscription no team device has used for that long
	// as idle: a week, so no current weekly window of it was used.
	IdleAfter = 7 * 24 * time.Hour
)

// Report is everything both views show. The console draws it as one page:
// what needs attention, the subscriptions, the devices against the
// subscriptions, and this device's projects.
type Report struct {
	SchemaVersion int       `json:"schema_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Collector     Collector `json:"collector"`
	// Attention is what needs attention now, most urgent first.
	Attention []Attention `json:"attention"`
	// Providers are this device's sources and accounts.
	Providers []Provider `json:"providers"`
	// Projects are this device's projects over every account, in the order
	// PROJECTS shows them by 7d: the most burn first.
	Projects []Project `json:"projects"`
	Team     Team      `json:"team"`
	// Cost is what the team's subscriptions cost. A report saved before it
	// has none.
	Cost *Cost `json:"cost"`

	// inOut says Fill gave this device's accounts or projects their input
	// plus output as burn, from a report saved before burn, so PROJECTS
	// and USAGE name that unit.
	inOut bool
}

type Collector struct {
	Version       string     `json:"version"`
	Device        string     `json:"device"`
	DeviceLabel   string     `json:"device_label"`
	OSUser        string     `json:"os_user"`
	Name          string     `json:"name"` // DeviceName of DeviceLabel and OSUser
	Team          string     `json:"team"`
	LastRunAt     *time.Time `json:"last_run_at"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastError     *string    `json:"last_error"`
	LastErrorAt   *time.Time `json:"last_error_at"`
	Relay         Relay      `json:"relay"`
	Schedule      Schedule   `json:"schedule"`
	Update        Update     `json:"update"`
	// Health is the collection, the relay, and the update, in that order,
	// as the header shows them. A report saved before it has none until
	// Fill gives it one.
	Health []Health `json:"health"`
}

type Relay struct {
	URL        *string    `json:"url"`
	LastPushAt *time.Time `json:"last_push_at"`
	LastPullAt *time.Time `json:"last_pull_at"`
	Pending    bool       `json:"pending"`
	LastError  *string    `json:"last_error"`
}

type Schedule struct {
	Registered bool    `json:"registered"`
	Foreground bool    `json:"foreground"`
	Error      *string `json:"error"`
}

type Update struct {
	CheckedAt *time.Time `json:"checked_at"`
	Latest    *string    `json:"latest"`
	Staged    *string    `json:"staged"`
	Error     *string    `json:"error"`
	// Method is how this copy updates: MethodSelf, or MethodHomebrew,
	// where brew replaces it. A report saved before it has none until
	// Fill gives it MethodSelf.
	Method string `json:"method"`
	// Command is what a person runs to update a Homebrew copy; nil for
	// one that updates itself, and for root, whom Homebrew refuses.
	Command *string `json:"command"`
}

// How a copy of the collector updates.
const (
	MethodSelf     = "self"     // it replaces itself with each release
	MethodHomebrew = "homebrew" // brew replaces it
)

// Health items, and the statuses of each. An item is ok when nothing is
// wrong with it.
const (
	HealthCollection = "collection"
	HealthRelay      = "relay"
	HealthUpdate     = "update"

	HealthOK = "ok"

	CollectionNever       = "never"       // this device has never collected
	CollectionFailed      = "failed"      // the last run ended in an error
	CollectionUnscheduled = "unscheduled" // nothing runs the collector on a schedule

	RelayNone    = "none"    // no relay is set
	RelayFailing = "failing" // the last push to the relay, or read from it, failed
	RelayPending = "pending" // the newest snapshot has not reached the relay
	RelayStale   = "stale"   // the team was last read over an hour ago

	UpdateDev       = "dev"       // a build from source, which does not update itself
	UpdateStaged    = "staged"    // a newer release is installed; the next run uses it
	UpdateFailed    = "failed"    // the last update check, or what it installed, failed
	UpdateUnchecked = "unchecked" // there has been no update check
	UpdateAvailable = "available" // a newer release is out
)

// Health states: how an item is, and the color of its dot on the page.
const (
	LevelOK    = "ok"
	LevelWarn  = "warn"
	LevelError = "error"
	LevelOff   = "off"
	LevelInfo  = "info"
)

// Health is how one part of the collector is doing.
type Health struct {
	Item   string `json:"item"`
	Status string `json:"status"`
	State  string `json:"state"`
	// At is when the collector last collected, or when its last run failed;
	// the older of when this device last pushed to the relay and last read
	// the team from it; or when it last checked for a release.
	At *time.Time `json:"at"`
	// Release is the staged release, or the one available.
	Release *string `json:"release"`
}

// Attention kinds, most urgent first.
const (
	AttentionOut       = "out"        // a window is at 100%
	AttentionOver      = "over"       // a window will run out by its reset
	AttentionTight     = "tight"      // a logged-in account's window will end its reset 85% to 99% full
	AttentionOutside   = "outside"    // a window fills while the team spends next to nothing on it
	AttentionError     = "error"      // a device's collector or one of its harnesses fails
	AttentionNoReading = "no_reading" // a subscription in use has no reading, for the reason given
	AttentionSilent    = "silent"     // a device has not reported for a day
	AttentionDuplicate = "duplicate"  // a device was reinstalled, and its old record stays
	AttentionOld       = "old"        // devices run an older release
	AttentionUnder     = "under"      // past half of a window, its forecast is under 50%
	AttentionPoolRise  = "pool_rise"  // a window fills while the team counts next to nothing on it, and BB's Account Pooler serves its provider
	AttentionIdle      = "idle"       // no team device has used a paid subscription for a week
	AttentionCheck     = "check"      // nobody can say a subscription is still paid
	AttentionCost      = "cost"       // a new subscription, a change of plan, or of a list price, for 3 days
)

// Attention is one thing that needs attention. The fields that apply depend
// on Kind.
type Attention struct {
	Kind string `json:"kind"`
	// Subject is what the entry is about, and Text what to know, as the
	// console's ATTENTION line says them in full, its badge left out, with
	// clocks in this device's time zone.
	Subject string `json:"subject"`
	Text    string `json:"text"`
	// Provider, Account, and Name are the account of an out, over, tight,
	// under, or outside window, or of a subscription with no reading or
	// idle: its label and its short name.
	Provider string `json:"provider,omitempty"`
	Account  string `json:"account,omitempty"`
	Name     string `json:"name,omitempty"`
	// Window names the window when it is not the account's main one.
	Window string `json:"window,omitempty"`
	// Devices is the device of an error, silence, or duplicate, every
	// device on an old release, or the devices whose BB's Account Pooler
	// may fill a pool_rise window.
	Devices []string `json:"devices,omitempty"`
	// DeviceID is a duplicate's device id, the one to forget.
	DeviceID string `json:"device_id,omitempty"`
	// At is when an out window resets, when an over window runs out before
	// its reset, when an outside or pool_rise window began to rise, when a silent or
	// duplicate device last reported, when a device's last error happened,
	// when its collector says, the earliest BehindSince of old devices
	// that do not update themselves, when an idle subscription was last
	// used, when a subscription nobody can say is still paid was last
	// confirmed, or when a cost event happened.
	At *time.Time `json:"at,omitempty"`
	// ResetsAt is when an over, tight, or under window resets.
	ResetsAt *time.Time `json:"resets_at,omitempty"`
	// Percent is an over, tight, or under window's forecast at its reset,
	// or how many points an outside window rose.
	Percent *float64 `json:"percent,omitempty"`
	// ReadingAge is how old the reading is, in seconds, when it is stale,
	// or when an over window's forecast is Stopped.
	ReadingAge int64 `json:"reading_age_seconds,omitempty"`
	// Message is an error's text, the error a silent device last reported,
	// why a subscription has no reading, the label of the device that
	// replaced a duplicate, or the newest release for old devices.
	Message string `json:"message,omitempty"`
	// Limitations are what the releases of old devices cannot do, as in
	// TeamDevice.Limitations; such devices need a reinstall, and have an
	// entry of their own.
	Limitations []string `json:"limitations,omitempty"`
	// Event is the ID of a cost entry's event in Cost.Events.
	Event string `json:"event,omitempty"`
}

type Provider struct {
	Models   []string `json:"models,omitempty"`
	Provider string   `json:"provider"`
	Status   string   `json:"status"`
	Error    *string  `json:"error"`
	Homes    []string `json:"homes"`
	// CoveredSince is the start of the first hour this device's ledger holds
	// the provider's tokens for. Before it, the report knows nothing of them,
	// so a 90d period that starts earlier counts less than was spent.
	CoveredSince *time.Time `json:"covered_since"`
	Accounts     []Account  `json:"accounts"`
}

// Account is one account on this device.
type Account struct {
	Label string `json:"label"`
	// Name is the account's short name: the one the team gave it with
	// `ai-usage alias`, else the part of an email before the @, or the first
	// 8 characters of an id. Two that would be the same within a provider are
	// both the full label.
	Name    string `json:"name"`
	Current bool   `json:"current"`
	// Home is the harness home the account is logged in to now.
	Home string  `json:"home,omitempty"`
	Plan *string `json:"plan"`
	// State is the worst state of the account's windows that limit it: out,
	// over, tight, ok, or under, else unknown.
	State    string          `json:"state"`
	Quota    *Quota          `json:"quota"`
	Link     *Link           `json:"link"`
	Sessions int             `json:"sessions"`
	Tokens   snapshot.Tokens `json:"tokens"`
	Usage    Usage           `json:"usage"`
	Days     []int64         `json:"days"`
	// Burn is the account's weighted tokens in this device's local periods,
	// and Fresh its input, cache writes, and output in them. BurnDays is its
	// burn per local day, newest first: the first is the report's local day,
	// for up to 90 days, trailing zeros left out.
	Burn     Usage   `json:"burn"`
	Fresh    Usage   `json:"fresh"`
	BurnDays []int64 `json:"burn_days"`
	// TranscriptGaps are where a Claude account's transcripts miss tokens.
	// It is left out for other providers, and when there are none.
	TranscriptGaps *TranscriptGaps `json:"transcript_gaps,omitempty"`
	LinkedUsage    []LinkedUsage   `json:"linked_usage"`
	LastActiveAt   *time.Time      `json:"last_active_at"`
	Projects       []Project       `json:"projects"`
}

// TranscriptGaps count, over the 90 days the ledger keeps, the replies of an
// account's Claude sessions whose transcript ends without a final token
// count, and the sessions whose Claude Code count has over twice the output
// of their transcripts. Where Claude Code wrote its own count, ai-usage uses
// it.
type TranscriptGaps struct {
	NullSnapshots int `json:"null_snapshots"`
	OverTracked   int `json:"over_tracked"`
}

// Link names the account of another provider an account is assumed to bill
// through. On a team account the label is empty when the reading it shares
// matched no account, or several, on the device that sent it.
type Link struct {
	Provider string `json:"provider"`
	Label    string `json:"label"`
}

// LinkedUsage is what an account of another provider spent through this one.
// Those tokens are that account's, never added to this one's. A team entry
// also names that account and the devices it ran on.
type LinkedUsage struct {
	Provider string          `json:"provider"`
	Label    string          `json:"label,omitempty"`
	Devices  []string        `json:"devices,omitempty"`
	Sessions int             `json:"sessions"`
	Tokens   snapshot.Tokens `json:"tokens"`
}

// Quota is an account's reading. In the team view each window is the newest
// reading of it from any device, so windows can differ in age.
type Quota struct {
	// ObservedAt is the newest window's reading time.
	ObservedAt time.Time `json:"observed_at"`
	AgeSeconds int64     `json:"age_seconds"`
	// Stale says a window's reading is stale.
	Stale  bool   `json:"stale"`
	Source string `json:"source,omitempty"`
	// From names the provider whose linked account took the reading.
	From string `json:"from,omitempty"`
	// Device is the device whose reading is newest, and DeviceID its id.
	Device   string   `json:"device,omitempty"`
	DeviceID string   `json:"device_id,omitempty"`
	Windows  []Window `json:"windows"`
}

// Forecast states. A window at 100% is out; otherwise the state is the band
// its forecast falls in. Unknown is a window with no forecast: it reset
// since it was read, its length or reset time is unknown, or less than a
// tenth of it, or of a window a day or longer a day too, has passed and it
// is not over.
const (
	StateOut     = "out"
	StateOver    = "over"
	StateTight   = "tight"
	StateOK      = "ok"
	StateUnder   = "under"
	StateUnknown = "unknown"
)

type Window struct {
	Name     string     `json:"name"`
	Percent  float64    `json:"percent"`
	ResetsAt *time.Time `json:"resets_at"`
	Minutes  int        `json:"minutes,omitempty"`
	// Main is the account's main window, the weekly one where it has one.
	Main bool `json:"main"`
	// Limits is the main window, or one that limits the account more than
	// the main one does. The account's state is the worst of these, and the
	// page shows each one that is not the main window as a row of its own.
	Limits     bool      `json:"limits"`
	ObservedAt time.Time `json:"observed_at"`
	// Stale is a reading older than 6 hours of a window that is not full.
	// A full window stays full until it resets, however old the reading.
	Stale bool `json:"stale"`
	// Reset says the window reset since it was read, so how full it is now
	// is not known.
	Reset bool `json:"reset"`
	// Unread is a Claude 5-hour or weekly window the newest reading does not
	// cover: a request refused for a full window reads that window alone,
	// and says nothing of the others since.
	Unread   bool      `json:"unread,omitempty"`
	State    string    `json:"state"`
	Forecast *Forecast `json:"forecast"`
}

// Forecast is how full a window will be at its reset if it is used from now
// on at its pace.
type Forecast struct {
	// Percent is the forecast, as a whole percent up to 999.
	Percent float64 `json:"percent"`
	// Elapsed is the share of the window that had passed at the reading,
	// from 0 to 1.
	Elapsed float64 `json:"elapsed"`
	// RunsOutAt is when the window reaches 100% at that pace, when the
	// forecast is over 100% before it is rounded. At exactly 100% the
	// window runs out at its reset, and this is nil.
	RunsOutAt *time.Time `json:"runs_out_at"`
	// Stopped says RunsOutAt has passed, and the team last spent on the
	// account before it: the window would run out then at that pace, but
	// nothing says it did.
	Stopped bool `json:"stopped,omitempty"`
	// Basis is the pace the forecast takes: "window", the average since the
	// window began, or "recent", the pace since the newest reading a day
	// old where it is faster.
	Basis string `json:"basis"`
	// Pace is that pace, in percent of the window an hour.
	Pace float64 `json:"pace"`
}

// Usage is tokens in the report's periods. As usage, it is input plus
// output, cache left out, in UTC days that end with the report's: today is
// the report's UTC day, or, on the team's objects while Team.TodayLocal
// says so, the hours since local midnight, and 7d, 30d, and 90d are that
// many UTC days up to and including it. As burn, it is weighted tokens:
// every kind of token, each weighed by what the provider's API charges for
// it against input, in the same periods on the team's objects, and in this
// device's local periods on its own accounts and projects: today is the
// hours since local midnight, and 7d, 30d, and 90d are the last 168, 720,
// and 2160 hours.
type Usage struct {
	Today   int64 `json:"today"`
	Week    int64 `json:"7d"`
	Month   int64 `json:"30d"`
	Quarter int64 `json:"90d"`
}

// Project is usage in one project: a repository with its worktrees and
// subfolders, or a working folder outside any. On this device's list it is
// every account's; under an account, that account's.
type Project struct {
	// Path is the project's folder, and Folders how many working folders
	// count under it. A report saved before Folders has 0 until Fill gives
	// it 1.
	Path     string          `json:"path"`
	Folders  int             `json:"folders"`
	Sessions int             `json:"sessions"`
	Tokens   snapshot.Tokens `json:"tokens"`
	Usage    Usage           `json:"usage"`
	// Burn is the project's weighted tokens in the local periods, and Fresh
	// its input, cache writes, and output in them. Active counts its sessions
	// last active in each: Sessions counts those with tokens in 90 days.
	Burn   Usage  `json:"burn"`
	Fresh  Usage  `json:"fresh"`
	Active Counts `json:"active_sessions"`
	// Providers are the harnesses that used it, most tokens first.
	Providers    []string   `json:"providers,omitempty"`
	LastActiveAt *time.Time `json:"last_active_at"`
	// Team is the other devices of the team that work in the same
	// repository, by its origin, the most burn in 7 days first. Only this
	// device's list has it, and only for such a repository.
	Team []ProjectDevice `json:"team,omitempty"`
	// TeamBurn is what the devices in Team burned in it together, as TEAM
	// shows it; nil when Team is empty.
	TeamBurn *Usage `json:"team_burn,omitempty"`
}

// ProjectDevice is another device's use of a project this device works in
// too, over the device's accounts, in UTC days as the device sent them.
type ProjectDevice struct {
	Device string `json:"device"`
	Name   string `json:"name"`
	// Providers are the providers of the device's accounts that used it.
	Providers []string `json:"providers"`
	// Sessions counts its sessions with tokens in 90 days.
	Sessions     int        `json:"sessions"`
	Burn         Usage      `json:"burn"`
	LastActiveAt *time.Time `json:"last_active_at"`
}

// Counts are how many of something fall in each of the report's periods.
type Counts struct {
	Today   int `json:"today"`
	Week    int `json:"7d"`
	Month   int `json:"30d"`
	Quarter int `json:"90d"`
}

type Team struct {
	PulledAt *time.Time `json:"pulled_at"`
	// Latest is the newest collector release any device in the team runs,
	// or the newest this device's update check saw, whichever is newer.
	Latest *string `json:"latest_version"`
	// Estimated says the burn of some device is estimated from its input
	// and output, as a release before v0.4.0 sends no burn. HeldBackBy are
	// the devices whose release keeps this device from sending its own, and
	// EstimatedReason says why, and what to do, in a line.
	Estimated       bool     `json:"estimated"`
	HeldBackBy      []string `json:"held_back_by"`
	EstimatedReason *string  `json:"estimated_reason"`
	// CyclesHeldBackBy are the devices whose release keeps this device from
	// sending its quota cycles, and CyclesReason says why, and what to do,
	// in a line, while this device has cycles the team does not get.
	CyclesHeldBackBy []string `json:"cycles_held_back_by"`
	CyclesReason     *string  `json:"cycles_reason"`
	// TodayLocal says the team's today is the hours since this device's
	// local midnight, as every device sends its hours by UTC hour, instead
	// of the report's UTC day. A device that sent none yet counts its UTC
	// day. 7d, 30d, and 90d count UTC days either way.
	TodayLocal bool           `json:"today_local"`
	Devices    []TeamDevice   `json:"devices"`
	Providers  []TeamProvider `json:"providers"`
	Matrix     Matrix         `json:"matrix"`
}

type TeamDevice struct {
	Device           string     `json:"device"`
	Label            string     `json:"label"`
	OSUser           string     `json:"os_user"`
	Name             string     `json:"name"` // DeviceName of Label and OSUser
	This             bool       `json:"this_device"`
	CollectorVersion string     `json:"collector_version"`
	CollectedAt      time.Time  `json:"collected_at"`
	AgeSeconds       int64      `json:"age_seconds"`
	LastSuccessAt    *time.Time `json:"last_success_at"`
	LastError        *string    `json:"last_error"`
	// LastErrorAt is when the last error happened, as a collector from
	// v0.4.0 on says, and nil before.
	LastErrorAt *time.Time `json:"last_error_at"`
	// UpdateError is why the device's last release check failed, while no
	// newer release waits for its next run. It is nil for this device, whose
	// own update the header shows, and for a collector that does not say.
	UpdateError *string  `json:"update_error"`
	Sources     []Source `json:"sources"`
	// Error is what fails on the device now: a source's error, named after
	// its provider, else the last run's error when it is newer than the
	// last success.
	Error *string `json:"error"`
	// Silent is a device that has not reported for a day.
	Silent bool `json:"silent"`
	// Old is a device on an older release than the team's newest.
	Old bool `json:"old"`
	// BehindSince is, for an old device, its first run on the release it
	// runs that this device's reads of the team found after a newer one was
	// out: its run since the read before, so the time it did not run, as a
	// laptop asleep, does not count.
	BehindSince *time.Time `json:"behind_since"`
	// NotUpdating is an old device that does not update itself: it has
	// reported for BehindAfter since its BehindSince and is not silent.
	NotUpdating bool  `json:"not_updating"`
	Usage       Usage `json:"usage"`
	// Burn is the device's weighted tokens, estimated where BurnEstimated
	// says so.
	Burn          Usage `json:"burn"`
	BurnEstimated bool  `json:"burn_estimated"`
	// Gap is the longest time within the last 2 days this device's reads of
	// the team did not find the device's snapshot growing, when over an hour.
	Gap *Gap `json:"gap"`
	// ReplacedBy is the name of the device that reinstalled this one: the
	// same label and OS user, reporting while this one is silent.
	ReplacedBy *string `json:"replaced_by"`
	// Note is what the status view's NOTE says of the device, in full, with
	// clocks in this device's time zone; nil when it says nothing.
	Note *string `json:"note"`
	// Limitations are what the device's release cannot do:
	// "no_claude_quota" before v0.2.3, and "no_update_errors" before v0.2.5.
	Limitations []string `json:"limitations"`
	// Pooled are the providers whose sessions on the device go through BB's
	// Account Pooler, which serves each request from one of several
	// accounts: the device credits their tokens to the login of the folder
	// that holds their logs, which may not be the account that served them.
	Pooled []string `json:"pooled"`
}

// Gap is a time a device did not report: how long, and when it began.
type Gap struct {
	Seconds int64     `json:"seconds"`
	At      time.Time `json:"at"`
}

type Source struct {
	Provider string  `json:"provider"`
	Status   string  `json:"status"`
	Error    *string `json:"error"`
}

type TeamProvider struct {
	Provider string `json:"provider"`
	// Accounts are in the order the report lists them: the worst state
	// first (out, over, tight, ok, under, then unknown), ties to the one
	// with less left, then by label.
	Accounts []TeamAccount `json:"accounts"`
}

// TeamAccount adds tokens across devices. Each window of the quota is the
// newest reading any device has of it; percentages are never added.
type TeamAccount struct {
	Label string `json:"label"`
	Name  string `json:"name"`
	// Alias is the name the team gave the account, when it has one. The
	// account goes by it unless another account of the provider goes by it
	// too; then Name is the full label.
	Alias *string `json:"alias"`
	// Subscription is an account with a quota of its own, such as Antigravity.
	// Hermes is a harness: what it spends through a login is that
	// login's, and its other accounts, such as API keys, have no quota.
	Subscription bool `json:"subscription"`
	// Current says the account is logged in on this device.
	Current bool     `json:"current"`
	Devices []string `json:"devices"`
	Plan    *string  `json:"plan"`
	State   string   `json:"state"`
	Quota   *Quota   `json:"quota"`
	Link    *Link    `json:"link"`
	// Sessions and Tokens are over the 90 days the devices keep. Usage is
	// the account's own input plus output; what linked accounts spent
	// through it is in LinkedUsage and in the matrix.
	Sessions int             `json:"sessions"`
	Tokens   snapshot.Tokens `json:"tokens"`
	Usage    Usage           `json:"usage"`
	// Users counts the devices with tokens on the account since its main
	// window began, or in the last 7 days when it has none, what linked
	// accounts spent through it included. Busiest is the one with the most.
	Users        int           `json:"users"`
	Busiest      *string       `json:"busiest"`
	LastActiveAt *time.Time    `json:"last_active_at"`
	PerDevice    []DeviceUsage `json:"per_device"`
	LinkedUsage  []LinkedUsage `json:"linked_usage"`
	// Burn is the account's own weighted tokens, estimated where
	// BurnEstimated says so.
	Burn          Usage `json:"burn"`
	BurnEstimated bool  `json:"burn_estimated"`
	// NoReading is why a subscription has no reading of its main window,
	// with what to do, when that is known. For the unknown account, the
	// tokens no login was known for, it is why and where, as a device that
	// holds them says.
	NoReading *string `json:"no_reading"`
	// Outside is a window that filled in the last day while the team spent
	// next to nothing on it: someone outside the team uses it.
	Outside *Outside `json:"outside"`
	// PoolRise is such a window of a provider whose sessions go through
	// BB's Account Pooler on a team device, in place of Outside: the pool
	// serves its sessions from several accounts and their tokens count for
	// the login of the folder that holds their logs, so the pool's sessions
	// may have filled it.
	PoolRise *PoolRise `json:"pool_rise"`
	// Utilization is the history of a subscription's windows: each window
	// with a period that ended, the main one first, then the longest.
	Utilization []Utilization `json:"utilization"`
}

// Utilization is one quota window's history: how full each of its periods
// was before it reset, as the fullest reading any device took of it.
type Utilization struct {
	Window string `json:"window"`
	// Main is the account's main window, the weekly one where it has one.
	Main bool `json:"main"`
	// Cycles are the window's periods that ended, newest first: those of
	// the last 90 days, and of a window shorter than a day the last 12.
	Cycles []Cycle `json:"cycles"`
	// Out counts the cycles that ran out, and Average is their mean
	// percent.
	Out     int     `json:"out"`
	Average float64 `json:"average"`
}

// Cycle is one period of a quota window that ended: when it reset, how full
// it was, and when it was last read.
type Cycle struct {
	// ResetsAt is when the period was to reset. A window can reset early,
	// as Codex's may: a newer period of it then began before this time,
	// which may still be to come.
	ResetsAt time.Time `json:"resets_at"`
	// Percent is the fullest reading of the period. A drop within it, as
	// when the provider takes usage back, does not lower it.
	Percent    float64   `json:"percent"`
	LastReadAt time.Time `json:"last_read_at"`
	// Partial says the period was last read under 100% long before it
	// ended, 6 hours or a quarter of a window shorter than a day, so it may
	// have ended fuller.
	Partial bool `json:"partial"`
	// State is the band of Percent: out at 100% or more, tight from 85%,
	// ok from 50%, else under.
	State string `json:"state"`
}

// Outside is how many points a window rose since when, with no burn of the
// team's to match.
type Outside struct {
	Points float64   `json:"points"`
	Since  time.Time `json:"since"`
}

// PoolRise is an Outside that BB's Account Pooler may explain, and the team
// devices whose sessions of the account's provider go through it.
type PoolRise struct {
	Outside
	Devices []string `json:"devices"`
}

// DeviceUsage is one device's share of a team account.
type DeviceUsage struct {
	Device       string          `json:"device"`
	DeviceID     string          `json:"device_id"`
	Current      bool            `json:"current"`
	Sessions     int             `json:"sessions"`
	Tokens       snapshot.Tokens `json:"tokens"`
	Usage        Usage           `json:"usage"`
	Burn         Usage           `json:"burn"`
	LastActiveAt *time.Time      `json:"last_active_at"`
}

// Matrix is who spends what: every team device against every subscription,
// and the tokens that have no subscription.
type Matrix struct {
	// Columns are the subscriptions, grouped by provider in the order of
	// the team's providers and accounts, then one column per provider for
	// the tokens with no quota.
	Columns []Column `json:"columns"`
	// Rows are the devices, the most tokens in the last 7 days first.
	Rows []Row `json:"rows"`
}

type Column struct {
	Provider string `json:"provider"`
	// Label is the subscription's account, empty in a no-quota column.
	Label   string `json:"label,omitempty"`
	Name    string `json:"name"`
	NoQuota bool   `json:"no_quota"`
	State   string `json:"state"`
	// Percent is how full the subscription's main window is, when that is
	// known and it has not reset since.
	Percent *float64 `json:"percent"`
	// Usage is the team's tokens on the subscription, what Hermes spent
	// through the login included.
	Usage Usage `json:"usage"`
	// WindowTokens is the team's tokens since the main window began, what
	// Hermes spent through the login included.
	WindowTokens int64 `json:"window_tokens"`
	// Burn and WindowBurn are the same as weighted tokens.
	Burn       Usage `json:"burn"`
	WindowBurn int64 `json:"window_burn"`
	// WindowStart is when the main window began, which WindowTokens and
	// WindowBurn count from; nil when no main window is known.
	WindowStart *time.Time `json:"window_start"`
}

type Row struct {
	// Device is the device's label.
	Device   string `json:"device"`
	DeviceID string `json:"device_id"`
	// Cells has one entry per column.
	Cells []Cell `json:"cells"`
	Usage Usage  `json:"usage"`
	// Share is the device's part of the team's tokens, over every column. The
	// rows' shares add up to 100.
	Share Share `json:"share"`
	// Burn and BurnShare are the same as weighted tokens, estimated where
	// BurnEstimated says so.
	Burn          Usage `json:"burn"`
	BurnShare     Share `json:"burn_share"`
	BurnEstimated bool  `json:"burn_estimated"`
}

type Cell struct {
	Usage Usage `json:"usage"`
	// WindowTokens is the device's tokens since the column's main window
	// began.
	WindowTokens int64 `json:"window_tokens"`
	// Share is the device's part of the column's tokens: its tokens over
	// the team's. A column's shares add up to 100.
	Share Share `json:"share"`
	// Burn, WindowBurn, and BurnShare are the same as weighted tokens.
	Burn       Usage `json:"burn"`
	WindowBurn int64 `json:"window_burn"`
	BurnShare  Share `json:"burn_share"`
}

// Share is a part of a whole in each period, in percent. A period's is nil
// when the whole has no tokens in it.
type Share struct {
	Today   *float64 `json:"today"`
	Week    *float64 `json:"7d"`
	Month   *float64 `json:"30d"`
	Quarter *float64 `json:"90d"`
}

// Input is everything a report is built from.
type Input struct {
	Version  string
	RelayURL string
	Config   state.Config
	State    *state.State
	Key      *team.Key
	Doc      snapshot.Doc
	Team     collect.TeamCache
	Hostname string
	OSUser   string
	Now      time.Time
	// Folders are the projects of the working folders in State; a folder
	// missing from it is its own. Repos are the repository ids of the
	// projects whose repository has an origin, by project folder.
	Folders collect.Folders
	Repos   map[string]string
	// Samples are this device's runs of the last 2 days, oldest first, for
	// the pace of each window.
	Samples []state.Sample
	// Loc is the zone of this device's local days; nil is time.Local.
	Loc *time.Location
	// Homebrew says Homebrew installed this copy, and BrewCommand is what
	// upgrades it, "" for root.
	Homebrew    bool
	BrewCommand string
	// Cost is this device's cost store, nil for an empty one, and Prices
	// the price list in use, which PricesFrom says where it came from; a
	// list of no version is the built-in one.
	Cost       *cost.Store
	Prices     cost.Prices
	PricesFrom string
}
