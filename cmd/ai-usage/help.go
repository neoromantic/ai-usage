package main

import (
	"image/color"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/neoromantic/ai-usage/internal/view"
)

const helpIntro = "`ai-usage` collects AI harness usage on this device and shares it with a team. " +
	"It counts weighted tokens: every kind of token weighed by its API price, a proxy for quota. " +
	"Missed something, hit a bug, or found a workaround? Tell its maintainer with `ai-usage feedback`."

type helpSection struct {
	title string
	lines []helpLine
}

// helpLine is what to type and what it does. In what it does, `text` is
// typed as it is.
type helpLine struct{ what, does string }

// help is the help, in the order it is printed. A [SECTION] in a command
// is a section below, whose flags the command takes.
var help = []helpSection{
	{"REPORT", []helpLine{
		{"ai-usage [--json] [--offline] [VIEW] [DISPLAY]", "collect now and print the report"},
		{"ai-usage report [--json] [VIEW] [DISPLAY]", "print the last collected report, no collection"},
		{"ai-usage report --from FILE [VIEW] [DISPLAY]", "show a report saved with `--json`, such as a demo's, instead of this device's"},
		{"ai-usage status [--json] [DISPLAY]", "collector health: version, last success, last error; before the first run, how ai-usage is installed, creating nothing"},
		{"ai-usage collect [--quiet] [--json] [--offline] [--home DIR] [VIEW] [DISPLAY]",
			"what the system scheduler runs; `--home` overrides `AI_USAGE_HOME`"},
	}},
	{"TEAM", []helpLine{
		{"ai-usage team", "show the team fingerprint and devices"},
		{"ai-usage team key", "print the team private key (the only secret)"},
		{"ai-usage team join [KEY]", "join a team; the key is read from stdin when omitted"},
		{"ai-usage team forget-device ID", "remove a device's snapshot from the relay"},
		{"ai-usage alias [ACCOUNT NAME | ACCOUNT --clear]",
			"list or set the short name the whole team sees for an account; ACCOUNT is a label, a name, or PROVIDER:LABEL"},
	}},
	{"COST", []helpLine{
		{"ai-usage cost [--json] [DISPLAY]",
			"what the team's subscriptions cost a month, how much of it the team used over the last 4 weeks, and which device used it"},
		{"ai-usage cost set ACCOUNT [--price N] [--monthly|--yearly] [--renews DAY]",
			"type what a subscription costs each charge, a year's with `--yearly`, and its next charge, DAY as YYYY-MM-DD, or a day of the month when it is billed monthly; the whole team sees it"},
		{"ai-usage cost confirm|cancel ACCOUNT", "say a subscription is still paid, or that it was cancelled"},
		{"ai-usage cost reset ACCOUNT", "clear the typed price, cadence, and charge day, so the list price counts again"},
		{"ai-usage cost skip ACCOUNT renewal|price|still_paid", "never ask this device that question of the subscription again"},
		{"ai-usage cost never-ask [--undo]", "ask no cost questions on this device"},
		{"ai-usage cost prices", "the price list in use, when it was checked, and where it came from"},
	}},
	{"THIS DEVICE", []helpLine{
		{"ai-usage name show|set NAME|clear", "what the team calls this device, instead of its host name"},
		{"ai-usage home", "list the harness homes this device reads"},
		{"ai-usage home add PROVIDER DIR... [--quota-from PROVIDER:DIR]",
			"read more homes; `--quota-from` names the Codex or Grok home whose login these Hermes homes bill through"},
		{"ai-usage home remove PROVIDER DIR... [--forget]",
			"stop reading homes added before; `--forget` also drops their sessions, for homes another collector reads now"},
	}},
	{"RELAY", []helpLine{
		{"ai-usage relay show|set URL|clear", "choose the relay this device publishes to"},
		{"ai-usage relay serve [--addr :8080] [--client-ip-header NAME]", "run a relay (Upstash for Redis from `KV_REST_API_URL` and `KV_REST_API_TOKEN`, else memory)"},
	}},
	{"SCHEDULE", []helpLine{
		{"ai-usage schedule install", "register with the system scheduler, and let later runs keep it registered"},
		{"ai-usage schedule remove", "unregister, and stop later runs from registering again"},
		{"ai-usage schedule status", "whether the scheduler runs this binary with this state folder"},
		{"ai-usage schedule run",
			"collect every 15 minutes in the foreground, where there is no system scheduler, as in a container"},
	}},
	{"RELEASES", []helpLine{
		{"ai-usage update", "check for a release now; where Homebrew installed ai-usage, `brew upgrade` it"},
		{"ai-usage app install", "add the menu bar app of this release, on macOS 14 or later"},
		{"ai-usage uninstall [--forget] [--purge]",
			"remove the schedule, the menu bar app, and this binary, or say how where Homebrew installed it; `--forget` also drops this device from its team on the relay; `--purge` does that and removes the state folder, with the team key"},
		{"ai-usage version", "print this binary's version"},
	}},
	{"FEEDBACK", []helpLine{
		{"ai-usage feedback [--category KIND] [--contact HOW] MESSAGE|-",
			"tell ai-usage's maintainer, in your words, what happened: an option you could not find, a bug, a workaround, even one that worked, or thanks; KIND is friction, bug, feature, thanks, or frustration; `-` reads the message from stdin; nothing else is attached, and no reply comes unless you give `--contact`"},
		{"ai-usage feedback --agent [--category KIND] MESSAGE|-",
			"an AI agent's own observation, in its words, never the person's feelings; sent once the person allowed it, else printed as a draft"},
		{"ai-usage feedback agent on|off|status", "let AI agents send their own feedback, stop them, or show which it is; only you turn it on, at a terminal"},
	}},
	{"USAGE STATS", []helpLine{
		{"ai-usage telemetry [status] [--json]", "whether usage stats go to ai-usage's author, why, the install id, and its file"},
		{"ai-usage telemetry off|on", "stop sharing usage stats and forget the install id, or share them again"},
		{"ai-usage telemetry notice", "print the notice of what is shared, once, as the installers do"},
	}},
	{"VIEW", []helpLine{
		{"--projects", "every project on this device, not only the busiest"},
		{"--devices", "DEVICES as each device's status; `s` switches views in the interactive view"},
	}},
	{"DISPLAY", []helpLine{
		{"--color=auto|always|never", "auto colors a terminal, unless `NO_COLOR` is set or `TERM=dumb`"},
		{"--ascii", "ASCII glyphs; the default without a UTF-8 locale"},
		{"--width N", "columns, 80 to 160; default: the terminal's, else `COLUMNS`, else 80"},
		{"--plain", "print the report; on a terminal, the default is the interactive view, with every key under `?`"},
	}},
	{"ENVIRONMENT", []helpLine{
		{"AI_USAGE_HOME", "the state folder; `ai-usage status` shows where it is"},
		{"AI_USAGE_RELAY", "relay URL, overrides the configured one"},
		{"AI_USAGE_NAME", "this device's name in the team, over the configured one, in runs that see it"},
		{"AI_USAGE_NO_SCHEDULE", "set to skip scheduler registration on this run"},
		{"AI_USAGE_TELEMETRY", "`0` turns usage stats off, `1` on, `debug` prints each event instead of sending it"},
		{"DO_NOT_TRACK", "set to `1` to turn usage stats off, here and in other tools that read it"},
		{"CLAUDE_CONFIG_DIR", "another data folder for Claude Code"},
		{"CODEX_HOME", "another data folder for Codex"},
		{"GROK_HOME", "another data folder for Grok"},
		{"HERMES_HOME", "another data folder for Hermes"},
	}},
}

// writeHelp writes the help to w as the static report is written: in color
// on a terminal that takes it, and wrapped to the terminal's width.
func writeHelp(w io.Writer) {
	d := &display{color: "auto"}
	io.WriteString(d.writer(w), helpText(d.options(w, true)))
}

// The help's lines are indented. What a line does starts at a column right
// of the widest thing to type that leaves it half the width, one column for
// the commands and one for the flags and variables; a wider one leaves what
// it does for the next line. The help is at least helpMin wide and at most
// helpMax, to be read easily.
const (
	helpIndent = 2
	helpGap    = 3
	helpMin    = 60
	helpMax    = 120
)

// helpText is the help, width wide within helpMin and helpMax.
func helpText(o view.Options) string {
	width := min(max(o.Width, helpMin), helpMax)
	pt := newHelpPaint(o)
	cols := map[bool]int{}
	for _, s := range help {
		for _, l := range s.lines {
			if w := ansi.StringWidth(l.what); w <= width/2-helpIndent-helpGap {
				cmd := isCommand(l.what)
				cols[cmd] = max(cols[cmd], w+helpIndent+helpGap)
			}
		}
	}

	var b strings.Builder
	b.WriteString(strings.Join(pt.wrap(helpIntro, width), "\n") + "\n")
	for _, s := range help {
		b.WriteString("\n" + pt.style(s.title, toneHeading) + "\n")
		for _, l := range s.lines {
			col := cols[isCommand(l.what)]
			what := pt.syntax(l.what)
			ww := helpIndent + ansi.StringWidth(l.what)
			does := pt.wrap(l.does, width-col)
			b.WriteString(strings.Repeat(" ", helpIndent) + what)
			if ww+helpGap > col {
				b.WriteString("\n" + strings.Repeat(" ", col))
			} else {
				b.WriteString(strings.Repeat(" ", col-ww))
			}
			b.WriteString(strings.Join(does, "\n"+strings.Repeat(" ", col)) + "\n")
		}
	}
	return b.String()
}

// isCommand is whether what to type is a command, not a flag or a variable.
func isCommand(what string) bool { return strings.HasPrefix(what, "ai-usage") }

// tone is what a piece of the help is, for its style.
type tone int

const (
	tonePlain   tone = iota
	toneHeading      // a section heading
	toneProgram      // ai-usage, before each command
	toneCommand      // a command, typed as it is
	toneLiteral      // a flag, a value, or a variable, typed as it is
	toneArg          // a placeholder, such as DIR, to fill in
	toneSection      // a placeholder for the flags of a section
	tonePunct        // brackets, bars, commas, and ellipses
)

// helpPaint styles the help's text with the report's theme. Without color,
// headings and commands are still bold.
type helpPaint struct {
	color bool
	th    view.Theme
}

func newHelpPaint(o view.Options) helpPaint {
	return helpPaint{color: o.Color, th: view.NewTheme(o.Dark)}
}

func (p helpPaint) style(s string, t tone) string {
	st := lipgloss.NewStyle()
	if !p.color {
		if t == toneHeading || t == toneCommand {
			return st.Bold(true).Render(s)
		}
		return s
	}
	fg := func(c color.Color) lipgloss.Style { return st.Foreground(c) }
	switch t {
	case toneHeading:
		st = fg(p.th.Tight).Bold(true)
	case toneProgram:
		st = fg(p.th.Muted)
	case toneCommand:
		st = fg(p.th.Accent).Bold(true)
	case toneLiteral:
		st = fg(p.th.Accent)
	case toneArg:
		st = fg(p.th.OK)
	case toneSection:
		st = fg(p.th.Tight)
	case tonePunct:
		st = fg(p.th.Faint)
	default:
		return s
	}
	return st.Render(s)
}

// syntax styles what to type: the program, its commands, flags and their
// values, placeholders in capitals, and the brackets and bars between them.
// A capital name with an underscore is a variable, typed as it is.
func (p helpPaint) syntax(s string) string {
	var b strings.Builder
	flag := false
	for i, w := range syntaxWords(s) {
		t := tonePlain
		switch {
		case w == " ":
			flag = false
		case strings.Trim(w, helpPunct) == "":
			t = tonePunct
		case i == 0 && w == "ai-usage":
			t = toneProgram
		// A flag's value, as in --color=auto, is typed as the flag is.
		case flag, strings.HasPrefix(w, "-"), strings.HasPrefix(w, ":"), strings.Contains(w, "_"):
			t, flag = toneLiteral, flag || strings.HasPrefix(w, "-")
		case helpSectionNamed(w):
			t = toneSection
		case strings.ToUpper(w) == w:
			t = toneArg
		default:
			t = toneCommand
		}
		b.WriteString(p.style(w, t))
	}
	return b.String()
}

func helpSectionNamed(s string) bool {
	for _, sec := range help {
		if sec.title == s {
			return true
		}
	}
	return false
}

const helpPunct = "[]|,=."

// syntaxWords splits s into words, spaces, and runs of punctuation.
func syntaxWords(s string) []string {
	kind := func(r rune) int {
		switch {
		case r == ' ':
			return 0
		case strings.ContainsRune(helpPunct, r):
			return 1
		}
		return 2
	}
	var out []string
	start, prev := 0, ' '
	for i, r := range s {
		if i > start && (r == ' ' || kind(r) != kind(prev)) {
			out = append(out, s[start:i])
			start = i
		}
		prev = r
	}
	return append(out, s[start:])
}

// wrap styles text, where `text` is typed as it is, and breaks it into
// lines of at most width columns between words.
func (p helpPaint) wrap(text string, width int) []string {
	var lines []string
	var line strings.Builder
	n := 0
	code := false
	for w := range strings.FieldsSeq(text) {
		ww := 0
		var styled strings.Builder
		for i, part := range strings.Split(w, "`") {
			if i > 0 {
				code = !code
			}
			if part == "" {
				continue
			}
			ww += ansi.StringWidth(part)
			if code {
				styled.WriteString(p.code(part))
			} else {
				styled.WriteString(part)
			}
		}
		if n > 0 && n+1+ww > width {
			lines = append(lines, line.String())
			line.Reset()
			n = 0
		}
		if n > 0 {
			line.WriteString(" ")
			n++
		}
		line.WriteString(styled.String())
		n += ww
	}
	return append(lines, line.String())
}

// code styles text typed as it is: the program as a command, anything else
// as a flag or a variable.
func (p helpPaint) code(s string) string {
	if s == "ai-usage" {
		return p.style(s, toneCommand)
	}
	return p.style(s, toneLiteral)
}
