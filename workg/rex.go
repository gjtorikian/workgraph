package main

import (
	"context"
	"encoding/json"
	"fmt"
	extension "github.com/gjtorikian/workgraph/rex"
	"github.com/gjtorikian/workgraph/workg/client"
	"github.com/spf13/cobra"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The extension has one source file, in the rex directory. Its digest names
// the installed file and shows local changes to that file.
var lua = extension.Bundle
var pin = digest(lua)

const begin = "-- >>> workg managed >>>"
const end = "-- <<< workg managed <<<"

func rexPath() string {
	if p := os.Getenv("WORKG_REX_BIN"); filepath.IsAbs(p) {
		return p
	}
	if p, e := exec.LookPath("rex"); e == nil {
		return p
	}
	return "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"
}
func rex(args ...string) (obj, error) {
	cmd := []string{"--autostart=false"}
	if server := os.Getenv("WORKG_REX_SERVER"); server != "" {
		if !strings.HasPrefix(server, "unix:///") {
			return nil, fail(5, "Rex must run on this host")
		}
		cmd = append(cmd, "-S", server)
	}
	timeout := 15 * time.Second
	if args[0] == "do" {
		timeout = 2 * time.Minute
		cmd = append(cmd, "--timeout", "115s")
	}
	cmd = append(cmd, args...)
	c, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	p := exec.CommandContext(c, rexPath(), cmd...)
	p.Env = []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "REX_SERVER=") && !strings.HasPrefix(e, "REX_CLIENT=") && !strings.HasPrefix(e, "REX_SESSION=") {
			p.Env = append(p.Env, e)
		}
	}
	b, e := p.Output()
	if e != nil {
		if exit, ok := e.(*exec.ExitError); ok {
			message := flat(string(exit.Stderr))
			if message == "" {
				message = "Run rex config check for details."
			}
			return nil, fail(5, "Rex "+args[0]+" failed. "+message)
		}
		return nil, fail(5, e.Error())
	}
	var o obj
	if len(b) > 0 && json.Unmarshal(b, &o) != nil {
		return nil, fail(5, "Unexpected Rex result")
	}
	return o, nil
}
func localRex() (obj, error) {
	h, e := rex("whoami", "--json")
	if e != nil {
		return nil, e
	}
	if !strings.HasPrefix(val(h, "endpoint"), "unix:///") {
		return nil, fail(5, "Expected the local Rex server")
	}
	return h, nil
}
func include(old, block string) (string, error) {
	a, b := strings.Index(old, begin), strings.Index(old, end)
	if a < 0 && b < 0 {
		if block == "" {
			return old, nil
		}
		return old + "\n" + block + "\n", nil
	}
	if a < 0 || b < a || strings.Count(old, begin) != 1 || strings.Count(old, end) != 1 {
		return "", fail(2, "Ambiguous managed include. Preserve init.lua and inspect it first.")
	}
	right := b + len(end)
	if block == "" {
		if a > 0 && old[a-1] == '\n' {
			a--
		}
		if right < len(old) && old[right] == '\n' {
			right++
		}
	}
	return old[:a] + block + old[right:], nil
}
func bundlePath(file string) string {
	return filepath.Join(filepath.Dir(file), "workgraph-"+pin[:12]+".lua")
}
func setupRex(remove bool) error {
	cfg, e := rex("config", "check", "--json")
	if e != nil {
		return e
	}
	path := val(cfg, "path")
	if !filepath.IsAbs(path) {
		return fail(5, "Unknown config path")
	}
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return fail(5, "Refusing to replace a linked Rex config")
	}
	b, e := os.ReadFile(path)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	exists := e == nil
	original := string(b)
	bundle := bundlePath(path)
	old, err := os.ReadFile(bundle)
	if err == nil && digest(string(old)) != pin {
		return fail(5, "Installed bundle has local changes")
	}
	hadBundle := err == nil
	block := ""
	if !remove {
		c, e := client.Connect(ctx, opt.profile)
		if e != nil {
			return e
		}
		bin, _ := os.Executable()
		profile, _ := filepath.Abs(opt.profile)
		block = begin + "\n" + "do\n  local install = dofile(" + strconv.Quote(bundle) + ")\n  install(" + strconv.Quote(bin) + ", " + strconv.Quote(profile) + ", " + strconv.Quote(c.Meta.HostID) + ")\nend\n" + end
	}
	updated, e := include(original, block)
	if e != nil {
		return e
	}
	info := obj{"config": path, "bundle": bundle, "sha256": pin, "include": block, "dryRun": opt.dry, "changed": updated != original || (!remove && !hadBundle)}
	if opt.dry || updated == original && (remove || hadBundle) {
		return printResult(info, pretty(info))
	}
	if _, e = localRex(); e != nil {
		return e
	}
	if !remove && !hadBundle {
		if e = client.Private(bundle, []byte(lua)); e != nil {
			return e
		}
	}
	success := false
	defer func() {
		if !success && !hadBundle && !remove {
			os.Remove(bundle)
		}
	}()
	tmp := path + ".workg-" + client.UUID() + ".lua"
	defer os.Remove(tmp)
	if e = client.Private(tmp, []byte(updated)); e != nil {
		return e
	}
	if _, e = rex("config", "check", tmp, "--json"); e != nil {
		return e
	}
	if exists {
		backup := path + ".backup-" + client.UUID()
		if e = client.Private(backup, b); e != nil {
			return e
		}
		info["backup"] = backup
	}
	if e = os.Rename(tmp, path); e != nil {
		return e
	}
	if _, e = rex("config", "reload", "--json"); e != nil {
		if exists {
			if restore := client.Private(path, b); restore != nil {
				return restore
			}
		} else {
			os.Remove(path)
		}
		rex("config", "reload", "--json")
		return e
	}
	success = true
	if remove && hadBundle && !strings.Contains(updated, bundle) {
		os.Remove(bundle)
	}
	return printResult(info, pretty(info))
}

type binding struct {
	Session          string
	Blocks           map[string]string
	RehearsalProfile string `json:",omitempty"`
}

// Only the launcher can mark a disposable Inbox. The palette supplies the
// current session, never a profile path or an executable.
func rehearsalProfile(session string) (string, error) {
	files, e := filepath.Glob(filepath.Join(client.State(), "rex-*.json"))
	if e != nil {
		return "", e
	}
	var profile string
	for _, file := range files {
		var b binding
		data, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(data, &b) != nil || b.Session != session || b.RehearsalProfile == "" {
			continue
		}
		if profile != "" || session == "" || !filepath.IsAbs(b.RehearsalProfile) || b.Blocks["inbox"] == "" {
			return "", fail(5, "Invalid or ambiguous rehearsal session")
		}
		profile = b.RehearsalProfile
	}
	if profile == "" {
		return "", fail(3, "Join the temporary Workgraph rehearsal first")
	}
	return profile, nil
}

func checkRehearsal() error {
	s, e := cli.Work(ctx, true)
	if e != nil {
		return e
	}
	if len(s.Projects) != 1 || s.Projects[0].ID != "demo" || s.Projects[0].Name != "Rehearsal" || !s.Projects[0].Paused {
		return fail(4, "Expected a paused, single-project rehearsal host")
	}
	return nil
}

func rexRehearsal(session string) error {
	profile, e := rehearsalProfile(session)
	if e != nil {
		return e
	}
	cli, e = client.Connect(ctx, profile)
	if e != nil {
		return e
	}
	b, _, e := rexBinding()
	if e != nil {
		return e
	}
	if b.Session != session || b.RehearsalProfile != profile || b.Blocks["inbox"] == "" {
		return fail(4, "Rehearsal Inbox changed or closed")
	}
	if e = checkRehearsal(); e != nil {
		return e
	}
	return emit(obj{"hostId": cli.Meta.HostID, "profile": profile, "session": session})
}

func rexBinding() (binding, string, error) {
	h, e := localRex()
	if e != nil {
		return binding{}, "", e
	}
	file := filepath.Join(client.State(), "rex-"+digest(cli.Meta.HostID+"-"+val(h, "host_id"))+".json")
	b := binding{Blocks: map[string]string{}}
	if old, err := os.ReadFile(file); err == nil {
		if json.Unmarshal(old, &b) != nil || b.Blocks == nil {
			return b, file, fail(5, "Invalid Rex binding")
		}
	}
	if b.Session != "" {
		all, e := rex("session", "ls", "--json")
		if e != nil {
			return b, file, e
		}
		if !hasID(all, "sessions", "session_id", b.Session) {
			b = binding{Blocks: map[string]string{}}
		} else {
			blocks, e := rex("block", "ls", "-s", b.Session, "--json")
			if e != nil {
				return b, file, e
			}
			for key, id := range b.Blocks {
				if !hasID(blocks, "blocks", "block_id", id) {
					delete(b.Blocks, key)
				}
			}
		}
	}
	return b, file, nil
}
func hasID(data obj, list, key, id string) bool {
	items, _ := data[list].([]any)
	for _, x := range items {
		row, _ := x.(obj)
		if val(row, key) == id {
			return true
		}
	}
	return false
}
func firstID(data obj, key string) (string, error) {
	ids, _ := data[key].([]any)
	if len(ids) == 0 {
		return "", fail(5, "Missing Rex block ID")
	}
	return fmt.Sprint(ids[0]), nil
}
func rexOpen(ref string) error {
	if ref != "" {
		s, e := cli.Work(ctx, true)
		if e != nil {
			return e
		}
		i, e := s.Resolve(ref)
		if e != nil {
			return e
		}
		ref = i.Target.Ref()
	}
	if e := os.MkdirAll(client.State(), 0700); e != nil {
		return e
	}
	guard, e := os.OpenFile(filepath.Join(client.State(), "rex.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer guard.Close()
	if e = syscall.Flock(int(guard.Fd()), syscall.LOCK_EX); e != nil {
		return e
	}
	b, file, e := rexBinding()
	if e != nil {
		return e
	}
	save := func() error { content, _ := json.Marshal(b); return client.Private(file, content) }
	bin, _ := os.Executable()
	profile, _ := filepath.Abs(opt.profile)
	if os.Getenv("WORKG_REX_REHEARSAL") == "1" {
		if e = checkRehearsal(); e != nil {
			return e
		}
		if b.Session != "" && b.RehearsalProfile != profile {
			return fail(4, "Session already bound outside this rehearsal")
		}
		b.RehearsalProfile = profile
	}
	monitor := []string{"--shell=none", "--", bin, "--profile", profile, "watch", "--activity"}
	if b.Session == "" {
		label := "Workgraph"
		if b.RehearsalProfile != "" {
			label = "Workgraph rehearsal " + digest(cli.Meta.HostID)[:6]
		}
		sessions, e := rex("session", "ls", "--json")
		if e != nil {
			return e
		}
		if hasID(sessions, "sessions", "label", label) {
			label += " " + digest(cli.Meta.HostID)[:6]
		}
		created, e := rex(append([]string{"new", label, "--window", "Inbox", "--json"}, monitor...)...)
		if e != nil {
			return e
		}
		b.Session = val(created, "session_id")
		windows, _ := created["initial_windows"].([]any)
		if b.Session == "" || len(windows) == 0 {
			return fail(5, "Session creation failed")
		}
		w, _ := windows[0].(obj)
		id, e := firstID(w, "block_ids")
		if e != nil {
			return e
		}
		b.Blocks["inbox"] = id
		if e = save(); e != nil {
			return e
		}
	}
	ensure := func(key, label string, args ...string) error {
		if b.Blocks[key] != "" {
			return nil
		}
		created, e := rex(append([]string{"window", "new", "-s", b.Session, "--json", "--focus=false", label}, args...)...)
		if e != nil {
			return e
		}
		id, e := firstID(created, "block_ids")
		if e != nil {
			return e
		}
		b.Blocks[key] = id
		return save()
	}
	if e = ensure("inbox", "Inbox", monitor...); e != nil {
		return e
	}
	// A disposable test should never open a login shell bound to the
	// operator's real profile. The rehearsal owns just its monitor.
	if b.RehearsalProfile == "" {
		if e = ensure("command", "Command"); e != nil {
			return e
		}
	}
	key := "inbox"
	if ref != "" {
		key = ref
		label := "Issue " + strings.SplitN(ref, "/", 2)[1]
		if e = ensure(key, label, "--shell=none", "--", bin, "--profile", profile, "watch", "--", ref); e != nil {
			return e
		}
	}
	if _, e = rex("focus", "-s", b.Session, b.Blocks[key]); e != nil {
		return e
	}
	out := obj{"hostId": cli.Meta.HostID, "session": b.Session, "block": b.Blocks[key], "ref": key}
	return printResult(out, "Workgraph opened in Rex · "+key+"  "+b.Session)
}
func choices() error {
	b, _, e := rexBinding()
	if e != nil {
		return e
	}
	s, e := cli.Work(ctx, true)
	if e != nil {
		return e
	}
	rows := []obj{}
	for _, i := range groups(s.Issues) {
		if group(i) == "Archive" {
			continue
		}
		row := obj{"group": group(i), "title": flat(i.Title), "target": i.Target, "ref": i.Target.Ref(), "label": flat(refLabel(s, i)), "actions": i.Actions, "displayState": inboxState(i, s.AsOf), "attention": i.Attention, "pullRequest": i.PR, "canSuggest": canSuggest(i), "reviewTask": reviewTask(i), "pushStatus": i.PushStatus}
		if linked, title := (model{s: s}).linkedCard(i); title != "" {
			row["related"] = obj{"title": title, "ref": linked.Target.Ref(), "state": humanState(linked)}
		} else if saved, ok := (model{s: s}).savedEdit(i); ok {
			row["related"] = obj{"title": "View saved edit", "ref": saved.Target.Ref(), "state": "Verified locally", "archived": true}
		}
		rows = append(rows, row)
	}
	focused := obj{}
	if b.Session != "" {
		ls, e := rex("window", "ls", "-s", b.Session, "--json")
		if e != nil {
			return e
		}
		windows, _ := ls["windows"].([]any)
		for _, w := range windows {
			r, _ := w.(obj)
			if r["window_id"] == ls["active_window_id"] {
				for ref, id := range b.Blocks {
					if r["focused_block_id"] == id && strings.Contains(ref, "/") {
						focused = obj{"ref": ref, "block": id}
					}
				}
			}
		}
	}
	return emit(obj{"hostId": cli.Meta.HostID, "session": b.Session, "commands": cli.Meta.Commands, "capabilities": cli.Meta.Capabilities, "commandId": client.UUID(), "issues": rows, "projects": s.Projects, "focused": focused})
}
func rexDoctor() error {
	h, e := localRex()
	if e != nil {
		return e
	}
	cfg, e := rex("config", "check", "--json")
	if e != nil {
		return e
	}
	path := val(cfg, "path")
	asset, _ := os.ReadFile(bundlePath(path))
	init, _ := os.ReadFile(path)
	installed := digest(string(asset)) == pin && strings.Contains(string(init), begin) && strings.Contains(string(init), "dofile("+strconv.Quote(bundlePath(path))+")")
	info := obj{"workg": version, "rex": val(h, "rex_version"), "rexHost": val(h, "host_id"), "rexCLI": rexPath(), "config": path, "diagnostics": cfg["diagnostics"], "installed": installed, "activity": "OSC 7501 · requires a connected client for visual verification", "bundle": pin}
	c, e := client.Connect(ctx, opt.profile)
	if e != nil {
		return e
	}
	info["hostId"] = c.Meta.HostID
	info["daemon"] = c.Meta.ServerVersion
	info["capabilities"] = c.Meta.Capabilities
	bin, _ := os.Executable()
	p, _ := filepath.Abs(opt.profile)
	installed = installed && strings.Contains(string(init), strconv.Quote(bin)+", "+strconv.Quote(p)+", "+strconv.Quote(c.Meta.HostID))
	info["installed"] = installed
	if !installed {
		f := fail(5, "Run workg rex install")
		f.Problem["diagnostics"] = info
		return f
	}
	if opt.interactive {
		if !tty() {
			return fail(2, "Interactive test requires a terminal")
		}
		fmt.Print(osc("state=working:id=workg/test:app=workg:title=" + field("Sample only")))
		defer fmt.Print(osc("state=clear:id=workg/test"))
		cli = c
		binding, _, err := rexBinding()
		if err != nil {
			return err
		}
		if binding.Session == "" {
			return fail(5, "Run workg rex open and join the Workgraph session first.")
		}
		sample, e := rex("do", "-s", binding.Session, "workgraph_sample", "--json")
		if e != nil {
			return e
		}
		if reason := val(sample, "skipped"); reason != "" && reason != "cancelled" {
			return fail(5, "Prompt skipped ("+reason+"). Connect a compatible client to the Workgraph session.")
		}
		info["sample"] = sample
	}
	return printResult(info, pretty(info))
}
func rexCommands(root *cobra.Command) {
	r := &cobra.Command{Use: "rex", Short: "Install, verify and open the native Rex integration"}
	root.AddCommand(r)
	rexReports(r)
	r.AddCommand(&cobra.Command{Use: "rehearsal SESSION", Hidden: true, Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, a []string) error { return rexRehearsal(a[0]) }})
	for _, name := range []string{"install", "uninstall", "doctor", "open", "choices", "resolve", "details", "edit-preview"} {
		c := &cobra.Command{Use: name, Args: cobra.NoArgs, RunE: func(_ *cobra.Command, a []string) error {
			switch name {
			case "install", "uninstall":
				return setupRex(name == "uninstall")
			case "doctor":
				return rexDoctor()
			case "open":
				return rexOpen(strings.Join(a, ""))
			case "choices":
				return choices()
			default:
				var req struct {
					Host         string `json:"hostId"`
					Target       client.Target
					Trace        string
					URL          string
					ProjectID    string
					Instructions string
					Explicit     bool
					ReviewPush   bool
				}
				if json.NewDecoder(os.Stdin).Decode(&req) != nil || req.Host != cli.Meta.HostID {
					return fail(4, "Host or input changed")
				}
				s, e := cli.Work(ctx, true)
				if e != nil {
					return e
				}
				if name == "resolve" && req.URL != "" {
					if !strings.HasPrefix(req.URL, "https://github.com/") {
						return fail(2, "Expected a GitHub PR URL")
					}
					a, err := reviewTarget(s, req.URL, false)
					if err != nil {
						return err
					}
					if a["projectId"] != req.ProjectID {
						return fail(4, "Project changed. Discover again.")
					}
					return emit(obj{"hostId": cli.Meta.HostID, "action": a})
				}
				i, e := s.Resolve(req.Target.Ref())
				if e != nil || i.Target != req.Target {
					return fail(4, "Issue changed")
				}
				if name == "edit-preview" {
					request := strings.TrimSpace(req.Instructions)
					if !(reviewTask(i) || canSuggest(i)) || !supports(i, "follow-up") || request == "" {
						return fail(4, "Choose the completed PR review first.")
					}
					if !req.Explicit && !requestsEdits(request) {
						return emit(obj{"hostId": cli.Meta.HostID, "askOnly": true})
					}
					c, err := reviewEditChoice(i, request)
					if err != nil {
						return err
					}
					push := req.ReviewPush && !req.Explicit && canPushEdits() && reviewPushRequest(request)
					if push {
						c.Action["pushReviewedHead"] = i.PR.Head
					}
					return emit(obj{"hostId": cli.Meta.HostID, "action": c.Action, "location": c.Location, "headSha": i.PR.Head, "url": i.PR.URL, "startLocal": !push && !req.Explicit && localEditRequest(request)})
				}
				if name == "details" {
					var d detail
					if err := cli.Get(ctx, i.Target.Path(), &d); err != nil {
						return err
					}
					if d.Issue.Target != i.Target {
						return fail(4, "Issue changed")
					}
					if req.Trace == "" {
						report := obj{"hostId": cli.Meta.HostID, "runs": d.Executions, "links": taskLinks(i, d)}
						if canEditReview(i) {
							report["editRequest"] = priorEditRequest(i, d)
						}
						if supports(i, "approve-plan") && d.Plan != "" {
							report["plan"] = planText(d.Plan)
						}
						return emit(report)
					}
					for _, r := range d.Executions {
						if r["traceId"] != req.Trace {
							continue
						}
						events, e := events(r, 0)
						if e != nil {
							return e
						}
						rows := events.Events
						if len(rows) > 200 {
							rows = rows[len(rows)-200:]
						}
						for _, row := range rows {
							row["summary"] = flat(val(row, "summary"))
						}
						return emit(obj{"hostId": cli.Meta.HostID, "events": rows})
					}
					return fail(3, "Unknown execution")
				}
				action, e := reviewTarget(s, i.Target.Ref(), false)
				if e != nil {
					return e
				}
				return emit(obj{"hostId": cli.Meta.HostID, "action": action})
			}
		}}
		if name == "open" {
			c.Use = "open [REF]"
			c.Args = cobra.MaximumNArgs(1)
		}
		if name == "details" || name == "choices" || name == "resolve" || name == "edit-preview" {
			c.Hidden = true
		}
		if name == "install" || name == "uninstall" {
			c.Flags().BoolVar(&opt.dry, "dry-run", false, "preview config include")
		}
		if name == "doctor" {
			c.Flags().BoolVar(&opt.interactive, "interactive", false, "test sample prompts and Activity")
		}
		r.AddCommand(c)
	}
}
