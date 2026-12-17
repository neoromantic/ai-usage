package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/term"

	"github.com/neoromantic/ai-usage/internal/fsutil"
	"github.com/neoromantic/ai-usage/internal/state"
)

// Feedback: a short message, in the sender's own words, to ai-usage's
// maintainer. Nothing else goes with it: no report, log, argument, or file,
// and a contact only when the person types one. It is not usage stats, and a
// feedback run records none.

// feedbackEndpoint receives feedback. Tests point it at a local server.
var feedbackEndpoint = "https://www.sergeybaus.com/api/feedback"

// feedbackWait is the wait before the second try, doubled before each one
// after. Tests make it 0.
var feedbackWait = time.Second

// feedbackTries is how many times a message is sent before giving up.
const feedbackTries = 3

// The longest message and contact the receiver takes, in UTF-16 code units.
const (
	feedbackMaxMessage = 4000
	feedbackMaxContact = 200
)

// feedbackCategories are the kinds a message may say it is.
var feedbackCategories = []string{"friction", "bug", "feature", "thanks", "frustration"}

// agentCategories are the kinds an agent's own observation may be: thanks
// and frustration are a person's feelings, which an agent does not speak for.
var agentCategories = []string{"friction", "bug", "feature"}

// stdinTerminal is whether stdin is a terminal a person types at. Tests
// replace it.
var stdinTerminal = func(stdin io.Reader) bool {
	f, ok := stdin.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// feedbackPayload is what the receiver takes.
type feedbackPayload struct {
	Product  string `json:"product"`
	Message  string `json:"message"`
	Source   string `json:"source"`
	Category string `json:"category,omitempty"`
	Version  string `json:"version,omitempty"`
	Contact  string `json:"contact,omitempty"`
}

// feedbackFile is feedback.json in the state folder.
type feedbackFile struct {
	// Agents is whether the person let agents send their own observations.
	Agents bool `json:"agents,omitempty"`
	// Pending is the message last sent without a receipt, by its hash, with
	// the key it went with, so the same message sent again is the same
	// submission to the receiver.
	Pending *feedbackPending `json:"pending,omitempty"`
}

type feedbackPending struct {
	Hash string `json:"hash"`
	Key  string `json:"key"`
}

func feedbackPath(d state.Dir) string { return d.Path("feedback.json") }

func loadFeedback(d state.Dir) (feedbackFile, error) {
	var f feedbackFile
	b, err := os.ReadFile(feedbackPath(d))
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	return f, err
}

func saveFeedback(d state.Dir, f feedbackFile) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFile(feedbackPath(d), append(b, '\n'), 0o600)
}

func cmdFeedback(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	d, err := state.DefaultDir()
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "agent" {
		switch {
		case len(args) == 2 && slices.Contains([]string{"on", "off", "status"}, args[1]):
			return feedbackAgent(d, args[1], stdin, stdout)
		case len(args) == 1:
			return usageError("feedback agent takes on, off, or status")
		}
	}

	p := feedbackPayload{Product: "ai-usage", Source: "human", Version: version}
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case a == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case a == "-" || !strings.HasPrefix(a, "-"):
			words = append(words, a)
		case name == "agent" && !hasValue:
			p.Source = "agent"
		case name == "category" || name == "contact":
			if !hasValue {
				if i+1 == len(args) {
					return usageError("--" + name + " takes a value")
				}
				i++
				value = args[i]
			}
			if name == "category" {
				p.Category = value
			} else {
				p.Contact = strings.TrimSpace(value)
			}
		case name == "h" || name == "help":
			return flag.ErrHelp
		default:
			return usageError("unknown flag " + a)
		}
	}

	if slices.Equal(words, []string{"-"}) {
		b, err := io.ReadAll(io.LimitReader(stdin, 64<<10))
		if err != nil {
			return err
		}
		words = []string{string(b)}
	}
	p.Message = strings.TrimSpace(strings.Join(words, " "))
	switch {
	case p.Message == "":
		return usageError("feedback needs a message: ai-usage feedback \"what happened\"")
	case len(utf16.Encode([]rune(p.Message))) > feedbackMaxMessage:
		return usageError(fmt.Sprintf("the message is longer than the receiver takes, %d characters", feedbackMaxMessage))
	case len(utf16.Encode([]rune(p.Contact))) > feedbackMaxContact:
		return usageError(fmt.Sprintf("--contact is longer than the receiver takes, %d characters", feedbackMaxContact))
	}
	kinds := feedbackCategories
	if p.Source == "agent" {
		kinds = agentCategories
		if p.Contact != "" {
			return usageError("--contact is the person's to give: an agent's own observation goes without one")
		}
	}
	if p.Category != "" && !slices.Contains(kinds, p.Category) {
		return usageError(fmt.Sprintf("--category is one of %s", strings.Join(kinds, ", ")))
	}

	f, err := loadFeedback(d)
	if err != nil {
		return err
	}
	if p.Source == "agent" && !f.Agents {
		fmt.Fprintln(stdout, "Draft, not sent: agents send their own feedback only once the person runs `ai-usage feedback agent on`.")
		fmt.Fprintln(stdout, "Show the person this draft. If they ask you to send it, run the same command without --agent.")
		fmt.Fprintln(stdout)
		if p.Category != "" {
			fmt.Fprintf(stdout, "  %s: ", p.Category)
		} else {
			fmt.Fprint(stdout, "  ")
		}
		fmt.Fprintln(stdout, p.Message)
		return nil
	}

	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	if f.Pending == nil || f.Pending.Hash != hash {
		f.Pending = &feedbackPending{Hash: hash, Key: newUUID()}
		if err := saveFeedback(d, f); err != nil {
			return err
		}
	}
	id, err := sendFeedback(ctx, body, f.Pending.Key)
	var (
		refused refusedError
		busy    busyError
	)
	if errors.As(err, &busy) {
		// The receiver kept nothing; the key stays, as it would for a retry.
		fmt.Fprintf(stderr, "Not sent yet: the receiver is busy. Run the same command again, with the same words, %s: it goes with the same key, %s.\n", busy, f.Pending.Key)
		return exitCode(1)
	}
	if err != nil && !errors.As(err, &refused) {
		// The receiver may have kept it: the key stays, so the same message
		// sent again is the same submission.
		fmt.Fprintf(stderr, "Delivery unconfirmed: %s. The maintainer may or may not have it.\n"+
			"Run the same command again, with the same words: it goes with the same key, %s, so the maintainer gets it at most once.\n", err, f.Pending.Key)
		return exitCode(1)
	}
	f.Pending = nil
	if serr := saveFeedback(d, f); serr != nil {
		return serr
	}
	if err != nil {
		return fmt.Errorf("feedback not sent: %w", err)
	}
	fmt.Fprintf(stdout, "Sent to ai-usage's maintainer. Receipt: %s\n", id)
	return nil
}

// refusedError is the receiver's answer that it will not take the message,
// so sending it again changes nothing.
type refusedError string

func (e refusedError) Error() string { return string(e) }

// busyError is the receiver's answer that it takes no more messages from
// here for a while, as when to try again.
type busyError string

func (e busyError) Error() string { return string(e) }

// retryAfter words a Retry-After of seconds as when to try again.
func retryAfter(h string) busyError {
	n, err := strconv.Atoi(strings.TrimSpace(h))
	switch {
	case err != nil || n <= 0:
		return "later"
	case n <= 90:
		return busyError(fmt.Sprintf("in %d seconds", n))
	}
	return busyError(fmt.Sprintf("in %d minutes", (n+59)/60))
}

// sendFeedback posts body with key, trying again with the same key after a
// network error or an answer that says to, and returns the receipt id.
func sendFeedback(ctx context.Context, body []byte, key string) (string, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	wait := feedbackWait
	var last error
	for try := range feedbackTries {
		if try > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(wait):
			}
			wait *= 2
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, feedbackEndpoint, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("User-Agent", "ai-usage/"+version)
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			last = err
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		var answer struct {
			ID      string `json:"id"`
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &answer)
		switch code := resp.StatusCode; {
		case code >= 200 && code < 300 && answer.ID != "":
			return answer.ID, nil
		case code >= 200 && code < 300:
			last = fmt.Errorf("the receiver answered %d without a receipt", code)
		case code == http.StatusTooManyRequests:
			// Trying again before Retry-After only extends the wait.
			return "", retryAfter(resp.Header.Get("Retry-After"))
		case code == http.StatusRequestTimeout || code >= 500:
			last = fmt.Errorf("the receiver answered %d", code)
		default:
			why := fmt.Sprintf("the receiver refused it (%d)", code)
			for _, s := range []string{answer.Error, answer.Message} {
				if s != "" {
					why += ": " + s
				}
			}
			if code == http.StatusConflict {
				// The key went with another message: the same command
				// sends this one with a new key.
				why += "; run the same command again to send it with a new key"
			}
			return "", refusedError(why)
		}
	}
	return "", last
}

// feedbackAgent shows, or lets the person change, whether agents may send
// their own observations. Only a person at a terminal turns it on.
func feedbackAgent(d state.Dir, sub string, stdin io.Reader, stdout io.Writer) error {
	f, err := loadFeedback(d)
	if err != nil {
		return err
	}
	switch {
	case sub == "status":
	case sub == "off":
		f.Agents = false
		if err := saveFeedback(d, f); err != nil {
			return err
		}
	case !stdinTerminal(stdin):
		return errors.New("only the person turns this on: run `ai-usage feedback agent on` yourself, in a terminal")
	default:
		fmt.Fprint(stdout, "Let AI agents send ai-usage's maintainer their own observations, such as a missing option or a workaround, without asking you each time? They never attach your files, logs, or contact. Type yes to allow: ")
		line, err := bufio.NewReader(io.LimitReader(stdin, 64)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(line), "yes") {
			fmt.Fprintln(stdout, "Nothing changed.")
			return nil
		}
		f.Agents = true
		if err := saveFeedback(d, f); err != nil {
			return err
		}
	}
	if f.Agents {
		fmt.Fprintln(stdout, "Agents may send their own feedback about ai-usage. `ai-usage feedback agent off` stops them.")
	} else {
		fmt.Fprintln(stdout, "Agents only draft feedback for you to send. `ai-usage feedback agent on` lets them send their own.")
	}
	return nil
}

// newUUID is a random UUID, version 4.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
