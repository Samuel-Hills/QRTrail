package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

const usageText = `qrtrail — command-line client for QRTrail

Usage:
  qrtrail login --server URL --username NAME [--password-stdin]
  qrtrail logout
  qrtrail status
  qrtrail campaign list|create|show|update ...
  qrtrail batch list|create ...
  qrtrail generate --campaign REF --count N (--label-prefix P | --batch ID) [--name N] [--design D] [--no-wait]
  qrtrail job show ID
  qrtrail code list|show|update ...
  qrtrail analytics [--campaign REF] [--batch ID] [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--format table|json]

Environment: QRTRAIL_SERVER, QRTRAIL_TOKEN (override the saved login).
Exit codes: 0 success, 1 error, 2 usage error.
`

// Run executes a CLI command and returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, usageText)
		return ExitOK
	}
	err := dispatch(args, stdout)
	if err == nil {
		return ExitOK
	}
	var u *usageErr
	if errors.As(err, &u) {
		fmt.Fprintln(stderr, "error:", u.msg)
		return ExitUsage
	}
	fmt.Fprintln(stderr, "error:", err)
	return ExitError
}

func dispatch(args []string, out io.Writer) error {
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "login":
		return cmdLogin(rest, out)
	case "logout":
		return saveConfig(fileConfig{})
	case "status":
		return cmdStatus(out)
	case "campaign":
		return cmdCampaign(rest, out)
	case "batch":
		return cmdBatch(rest, out)
	case "generate":
		return cmdGenerate(rest, out)
	case "job":
		return cmdJob(rest, out)
	case "code":
		return cmdCode(rest, out)
	case "analytics":
		return cmdAnalytics(rest, out)
	default:
		return usageError(fmt.Sprintf("unknown command %q; run 'qrtrail help'", cmd))
	}
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	if err := fs.Parse(args); err != nil {
		return nil, usageError(fs.Name() + ": " + err.Error())
	}
	return fs.Args(), nil
}

// ---- login / status ----

func cmdLogin(args []string, out io.Writer) error {
	fs := newFlags("login")
	server := fs.String("server", "", "server base URL, e.g. https://qr-admin.example.com")
	username := fs.String("username", "", "operator username")
	stdin := fs.Bool("password-stdin", false, "read the password from standard input")
	tokenName := fs.String("token-name", "cli", "name for the created API token")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	if *server == "" || *username == "" {
		return usageError("login requires --server and --username")
	}
	password, err := readPassword(*stdin)
	if err != nil {
		return err
	}
	c := newClientFor(*server, "")
	var resp struct {
		Token string `json:"token"`
	}
	if err := c.do("POST", "/auth/tokens", map[string]string{
		"username": *username, "password": password, "name": *tokenName,
	}, &resp); err != nil {
		return err
	}
	if err := saveConfig(fileConfig{Server: strings.TrimRight(*server, "/"), Token: resp.Token}); err != nil {
		return err
	}
	fmt.Fprintf(out, "Signed in to %s. The API token is stored in your user configuration file with restricted permissions.\n", *server)
	return nil
}

// readPassword takes the password from QRTRAIL_PASSWORD, stdin, or a
// non-echoing terminal prompt. It is never accepted as a command-line flag,
// where it would be visible in process listings.
func readPassword(fromStdin bool) (string, error) {
	if p := os.Getenv("QRTRAIL_PASSWORD"); p != "" {
		return p, nil
	}
	if fromStdin {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", usageError("no password available: set QRTRAIL_PASSWORD or use --password-stdin")
	}
	fmt.Fprint(os.Stderr, "Password: ")
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

func cmdStatus(out io.Writer) error {
	c, err := newClient()
	if err != nil {
		return err
	}
	var st map[string]any
	if err := c.do("GET", "/system/status", nil, &st); err != nil {
		return err
	}
	return printJSON(out, st)
}

// ---- campaigns ----

type campaign struct {
	ID           int64    `json:"id"`
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	Destination  string   `json:"destination"`
	Tags         []string `json:"tags"`
	CodeCount    int64    `json:"code_count"`
	RequestCount int64    `json:"request_count"`
}

func cmdCampaign(args []string, out io.Writer) error {
	if len(args) == 0 {
		return usageError("campaign requires a subcommand: list, create, show, update")
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "list":
		fs := newFlags("campaign list")
		asJSON := fs.Bool("json", false, "machine-readable output")
		if _, err := parseFlags(fs, rest); err != nil {
			return err
		}
		var resp struct {
			Items []campaign `json:"items"`
		}
		if err := c.do("GET", "/campaigns", nil, &resp); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(out, resp.Items)
		}
		tw := newTable(out)
		fmt.Fprintln(tw, "ID\tSLUG\tSTATUS\tCODES\tOPENS\tNAME")
		for _, x := range resp.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%d\t%s\n", x.ID, x.Slug, x.Status, x.CodeCount, x.RequestCount, x.Name)
		}
		return tw.Flush()

	case "create":
		fs := newFlags("campaign create")
		name := fs.String("name", "", "campaign name")
		slug := fs.String("slug", "", "URL-safe slug (default: derived from name)")
		dest := fs.String("destination", "", "default destination URL (https)")
		desc := fs.String("description", "", "description")
		tags := fs.String("tags", "", "comma-separated tags")
		asJSON := fs.Bool("json", false, "machine-readable output")
		if _, err := parseFlags(fs, rest); err != nil {
			return err
		}
		if *name == "" || *dest == "" {
			return usageError("campaign create requires --name and --destination")
		}
		body := map[string]any{"name": *name, "destination": *dest, "slug": *slug, "description": *desc, "tags": splitList(*tags)}
		var created campaign
		if err := c.do("POST", "/campaigns", body, &created); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(out, created)
		}
		fmt.Fprintf(out, "Created campaign %d (%s)\n", created.ID, created.Slug)
		return nil

	case "show":
		ref, asJSON, err := refAndJSON(rest, "campaign show")
		if err != nil {
			return err
		}
		var camp campaign
		if err := c.do("GET", "/campaigns/"+escape(ref), nil, &camp); err != nil {
			return err
		}
		if asJSON {
			return printJSON(out, camp)
		}
		fmt.Fprintf(out, "ID:          %d\nSlug:        %s\nName:        %s\nStatus:      %s\nDestination: %s\nTags:        %s\n",
			camp.ID, camp.Slug, camp.Name, camp.Status, camp.Destination, strings.Join(camp.Tags, ", "))
		return nil

	case "update":
		if len(rest) == 0 {
			return usageError("campaign update requires a campaign reference")
		}
		ref := rest[0]
		fs := newFlags("campaign update")
		name := fs.String("name", "", "new name")
		dest := fs.String("destination", "", "new default destination")
		status := fs.String("status", "", "active or archived")
		if _, err := parseFlags(fs, rest[1:]); err != nil {
			return err
		}
		body := map[string]any{}
		if *name != "" {
			body["name"] = *name
		}
		if *dest != "" {
			body["destination"] = *dest
		}
		if *status != "" {
			body["status"] = *status
		}
		if len(body) == 0 {
			return usageError("nothing to update")
		}
		var updated campaign
		if err := c.do("PATCH", "/campaigns/"+escape(ref), body, &updated); err != nil {
			return err
		}
		fmt.Fprintf(out, "Updated campaign %s (status %s)\n", updated.Slug, updated.Status)
		return nil
	}
	return usageError("unknown campaign subcommand " + sub)
}

// ---- batches ----

type batch struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Design      string `json:"design"`
	LabelPrefix string `json:"label_prefix"`
	CodeCount   int64  `json:"code_count"`
}

func cmdBatch(args []string, out io.Writer) error {
	if len(args) == 0 {
		return usageError("batch requires a subcommand: list, create")
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		fs := newFlags("batch list")
		campaignRef := fs.String("campaign", "", "campaign ID or slug")
		if _, err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if *campaignRef == "" {
			return usageError("batch list requires --campaign")
		}
		var resp struct {
			Items []batch `json:"items"`
		}
		if err := c.do("GET", "/campaigns/"+escape(*campaignRef)+"/batches", nil, &resp); err != nil {
			return err
		}
		tw := newTable(out)
		fmt.Fprintln(tw, "ID\tPREFIX\tCODES\tDESIGN\tNAME")
		for _, b := range resp.Items {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%s\t%s\n", b.ID, b.LabelPrefix, b.CodeCount, b.Design, b.Name)
		}
		return tw.Flush()

	case "create":
		fs := newFlags("batch create")
		campaignRef := fs.String("campaign", "", "campaign ID or slug")
		name := fs.String("name", "", "batch name")
		prefix := fs.String("label-prefix", "", "label prefix, e.g. ZRH")
		design := fs.String("design", "", "design label")
		dest := fs.String("destination", "", "optional batch-level destination override")
		if _, err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		if *campaignRef == "" || *name == "" || *prefix == "" {
			return usageError("batch create requires --campaign, --name and --label-prefix")
		}
		body := map[string]any{"name": *name, "label_prefix": *prefix, "design": *design}
		if *dest != "" {
			body["destination"] = *dest
		}
		var b batch
		if err := c.do("POST", "/campaigns/"+escape(*campaignRef)+"/batches", body, &b); err != nil {
			return err
		}
		fmt.Fprintf(out, "Created batch %d with prefix %s\n", b.ID, b.LabelPrefix)
		return nil
	}
	return usageError("unknown batch subcommand " + args[0])
}

// ---- generate / jobs ----

type job struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Error  string `json:"error"`
}

func cmdGenerate(args []string, out io.Writer) error {
	fs := newFlags("generate")
	campaignRef := fs.String("campaign", "", "campaign ID or slug")
	count := fs.Int("count", 0, "number of codes to generate")
	prefix := fs.String("label-prefix", "", "label prefix for a new batch, e.g. ZRH")
	batchID := fs.Int64("batch", 0, "existing batch ID to add codes to")
	name := fs.String("name", "", "name for a new batch (default: generated timestamp)")
	design := fs.String("design", "", "design label for a new batch")
	noWait := fs.Bool("no-wait", false, "return after the job is queued")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	if *count < 1 {
		return usageError("generate requires --count >= 1")
	}
	c, err := newClient()
	if err != nil {
		return err
	}

	id := *batchID
	if id == 0 {
		if *campaignRef == "" || *prefix == "" {
			return usageError("generate requires --campaign and --label-prefix (or --batch)")
		}
		n := *name
		if n == "" {
			n = "Batch " + time.Now().UTC().Format("2006-01-02 15:04")
		}
		var b batch
		if err := c.do("POST", "/campaigns/"+escape(*campaignRef)+"/batches",
			map[string]any{"name": n, "label_prefix": *prefix, "design": *design}, &b); err != nil {
			return err
		}
		id = b.ID
		if !*asJSON {
			fmt.Fprintf(out, "Created batch %d (%s-*)\n", b.ID, b.LabelPrefix)
		}
	}

	var j job
	if err := c.do("POST", fmt.Sprintf("/batches/%d/generate", id), map[string]int{"count": *count}, &j); err != nil {
		return err
	}
	if *noWait {
		if *asJSON {
			return printJSON(out, j)
		}
		fmt.Fprintf(out, "Queued job %d to generate %d codes\n", j.ID, *count)
		return nil
	}
	if !*asJSON {
		fmt.Fprintf(out, "Job %d queued for %d codes\n", j.ID, *count)
	}
	for {
		var cur job
		if err := c.do("GET", fmt.Sprintf("/jobs/%d", j.ID), nil, &cur); err != nil {
			return err
		}
		if !*asJSON {
			fmt.Fprintf(out, "\r%s: %d of %d", cur.Status, cur.Done, cur.Total)
		}
		switch cur.Status {
		case "succeeded":
			if !*asJSON {
				fmt.Fprintln(out)
				fmt.Fprintf(out, "Generated %d codes in batch %d\n", cur.Total, id)
			} else {
				return printJSON(out, cur)
			}
			return nil
		case "failed":
			if !*asJSON {
				fmt.Fprintln(out)
			}
			return fmt.Errorf("job %d failed after %d of %d codes: %s (completed codes were kept; re-run with --batch %d --count %d)",
				cur.ID, cur.Done, cur.Total, cur.Error, id, cur.Total-cur.Done)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func cmdJob(args []string, out io.Writer) error {
	if len(args) != 2 || args[0] != "show" {
		return usageError("usage: qrtrail job show ID")
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	var j map[string]any
	if err := c.do("GET", "/jobs/"+escape(args[1]), nil, &j); err != nil {
		return err
	}
	return printJSON(out, j)
}

// ---- codes ----

type code struct {
	ID           int64  `json:"id"`
	Label        string `json:"label"`
	PublicID     string `json:"public_id"`
	Status       string `json:"status"`
	RedirectURL  string `json:"redirect_url"`
	RequestCount int64  `json:"request_count"`
	Destination  string `json:"destination"`
	Source       string `json:"destination_source"`
	BatchID      *int64 `json:"batch_id"`
}

func cmdCode(args []string, out io.Writer) error {
	if len(args) == 0 {
		return usageError("code requires a subcommand: list, show, update")
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		fs := newFlags("code list")
		campaignRef := fs.String("campaign", "", "campaign ID or slug")
		batchID := fs.Int64("batch", 0, "batch ID")
		label := fs.String("label", "", "exact label")
		limit := fs.Int("limit", 100, "page size (1-500)")
		after := fs.Int64("after", 0, "continue after this internal code ID")
		asJSON := fs.Bool("json", false, "machine-readable output")
		if _, err := parseFlags(fs, args[1:]); err != nil {
			return err
		}
		q := fmt.Sprintf("/codes?limit=%d", *limit)
		if *campaignRef != "" {
			q += "&campaign=" + escape(*campaignRef)
		}
		if *batchID != 0 {
			q += fmt.Sprintf("&batch=%d", *batchID)
		}
		if *label != "" {
			q += "&label=" + escape(*label)
		}
		if *after != 0 {
			q += fmt.Sprintf("&after=%d", *after)
		}
		var resp struct {
			Items     []code `json:"items"`
			NextAfter *int64 `json:"next_after"`
		}
		if err := c.do("GET", q, nil, &resp); err != nil {
			return err
		}
		if *asJSON {
			return printJSON(out, resp)
		}
		tw := newTable(out)
		fmt.Fprintln(tw, "ID\tLABEL\tSTATUS\tOPENS\tREDIRECT URL")
		for _, it := range resp.Items {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%d\t%s\n", it.ID, it.Label, it.Status, it.RequestCount, it.RedirectURL)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		if resp.NextAfter != nil {
			fmt.Fprintf(out, "More codes: add --after %d\n", *resp.NextAfter)
		}
		return nil

	case "show":
		ref, asJSON, err := refAndJSON(args[1:], "code show")
		if err != nil {
			return err
		}
		id, err := resolveCode(c, ref)
		if err != nil {
			return err
		}
		var det map[string]any
		if err := c.do("GET", fmt.Sprintf("/codes/%d", id), nil, &det); err != nil {
			return err
		}
		if asJSON {
			return printJSON(out, det)
		}
		fmt.Fprintf(out, "Label:       %v\nStatus:      %v\nQR URL:      %v\nDestination: %v (%v)\nOpens:       %v\n",
			det["label"], det["status"], det["redirect_url"], det["destination"], det["destination_source"], det["request_count"])
		return nil

	case "update":
		if len(args) < 2 {
			return usageError("code update requires a code reference")
		}
		fs := newFlags("code update")
		dest := fs.String("destination", "", "set a code-specific destination")
		clearDest := fs.Bool("clear-destination", false, "remove the code-specific destination")
		status := fs.String("status", "", "active, disabled or archived")
		if _, err := parseFlags(fs, args[2:]); err != nil {
			return err
		}
		body := map[string]any{}
		if *dest != "" && *clearDest {
			return usageError("use either --destination or --clear-destination")
		}
		if *dest != "" {
			body["destination"] = *dest
		}
		if *clearDest {
			body["destination"] = nil
		}
		if *status != "" {
			body["status"] = *status
		}
		if len(body) == 0 {
			return usageError("nothing to update")
		}
		id, err := resolveCode(c, args[1])
		if err != nil {
			return err
		}
		var det map[string]any
		if err := c.do("PATCH", fmt.Sprintf("/codes/%d", id), body, &det); err != nil {
			return err
		}
		fmt.Fprintf(out, "Updated %v; destination is now %v (%v)\n", det["label"], det["destination"], det["destination_source"])
		return nil
	}
	return usageError("unknown code subcommand " + args[0])
}

// resolveCode accepts a numeric ID or an exact label such as ZRH-0001.
func resolveCode(c *client, ref string) (int64, error) {
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		return id, nil
	}
	var resp struct {
		Items []code `json:"items"`
	}
	if err := c.do("GET", "/codes?label="+escape(ref), nil, &resp); err != nil {
		return 0, err
	}
	if len(resp.Items) != 1 {
		return 0, fmt.Errorf("no code with label %q", ref)
	}
	return resp.Items[0].ID, nil
}

// ---- analytics ----

func cmdAnalytics(args []string, out io.Writer) error {
	fs := newFlags("analytics")
	campaignRef := fs.String("campaign", "", "campaign ID or slug")
	batchID := fs.Int64("batch", 0, "batch ID")
	from := fs.String("from", "", "first day, YYYY-MM-DD (UTC)")
	to := fs.String("to", "", "last day, YYYY-MM-DD (UTC)")
	format := fs.String("format", "table", "table or json")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	if *format != "table" && *format != "json" {
		return usageError("--format must be table or json")
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	q := "/analytics?"
	var parts []string
	if *campaignRef != "" {
		parts = append(parts, "campaign="+escape(*campaignRef))
	}
	if *batchID != 0 {
		parts = append(parts, fmt.Sprintf("batch=%d", *batchID))
	}
	if *from != "" {
		parts = append(parts, "from="+escape(*from))
	}
	if *to != "" {
		parts = append(parts, "to="+escape(*to))
	}
	q += strings.Join(parts, "&")

	var resp map[string]json.RawMessage
	if err := c.do("GET", q, nil, &resp); err != nil {
		return err
	}
	if *format == "json" {
		return printJSON(out, resp)
	}
	var t struct {
		Requests            int64 `json:"requests"`
		LikelyHumanOpens    int64 `json:"likely_human_opens"`
		SuspectedAutomation int64 `json:"suspected_automation"`
		HeadRequests        int64 `json:"head_requests"`
		Inactive            int64 `json:"inactive"`
	}
	_ = json.Unmarshal(resp["totals"], &t)
	fmt.Fprintf(out, "Link opens:           %d\nLikely human opens:   %d\nSuspected automation: %d\nHEAD requests:        %d\nInactive codes hit:   %d\n\n",
		t.Requests, t.LikelyHumanOpens, t.SuspectedAutomation, t.HeadRequests, t.Inactive)

	var top []struct {
		Label            string `json:"label"`
		Requests         int64  `json:"requests"`
		LikelyHumanOpens int64  `json:"likely_human_opens"`
	}
	_ = json.Unmarshal(resp["top_codes"], &top)
	if len(top) > 0 {
		tw := newTable(out)
		fmt.Fprintln(tw, "TOP CODE\tOPENS\tLIKELY HUMAN")
		for _, x := range top {
			fmt.Fprintf(tw, "%s\t%d\t%d\n", x.Label, x.Requests, x.LikelyHumanOpens)
		}
		return tw.Flush()
	}
	fmt.Fprintln(out, "No opens recorded for this selection.")
	return nil
}

// ---- helpers ----

func refAndJSON(args []string, name string) (string, bool, error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", false, usageError(name + " requires a reference")
	}
	fs := newFlags(name)
	asJSON := fs.Bool("json", false, "machine-readable output")
	if _, err := parseFlags(fs, args[1:]); err != nil {
		return "", false, err
	}
	return args[0], *asJSON, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func newTable(out io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
}

func printJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
