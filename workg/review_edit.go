package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/gjtorikian/workgraph/workg/client"
)

// Only inspect the leading request. A discussion about how to handle a
// finding stays read-only. Always send the operator's original scope intact.
var editIntro = regexp.MustCompile(`(?i)^(?:(?:ok(?:ay)?|please|can you|could you|would you|go ahead and|let['’]s)[,.!]? )+`)
var editRequest = regexp.MustCompile(`(?i)^(?:` +
	`handle|tackle|take care of|work on|fix|address|implement|apply|change|update|correct|repair|resolve|patch|edit` +
	`|add|remove|refactor|rewrite|adjust|clean up` +
	`|make (?:the|those|these) (?:edits|changes)` +
	`|do (?:all|the|these|those|both|just|only) (?:the )?(?:mediums?|lows?|highs?|nits?|fixes|edits|changes|findings|issues|work)` +
	`)\b`)

var discussionOnly = regexp.MustCompile(`(?i)\b(?:` +
	`(?:no (?:file |code )?(?:changes|edits)|(?:just|only) (?:explain|discuss|describe|suggest)|read-only mode)\b` +
	`|(?:do not|don['’]t) (?:edit|change|modify|touch) (?:any files|anything)(?:$|[.!?,])` +
	`)`)

func requestsEdits(text string) bool {
	words := strings.Join(strings.Fields(text), " ")
	return reviewPushRequest(text) || editRequest.MatchString(editIntro.ReplaceAllString(words, "")) && !discussionOnly.MatchString(words)
}

// Only complete, affirmative replies to a review can opt into publication.
// Never derive this from a saved request, review text or an edit preview.
var reviewPush = regexp.MustCompile(`(?i)^(?:(?:make|apply|implement|do|address|handle|fix|push)(?: and push)? (?:all )?(?:(?:the|these|those|your) )?(?:(?:suggested|proposed|recommended|review) )?(?:edits|changes|fixes|suggestions|findings)(?: and push(?: them)?)?|fix and push)(?:[, ]+please)?[.!]*$`)

func reviewPushRequest(text string) bool {
	words := strings.Join(strings.Fields(text), " ")
	return reviewPush.MatchString(editIntro.ReplaceAllString(words, ""))
}

func canPushEdits() bool {
	return cli != nil && slices.Contains(cli.Meta.Capabilities, "review-edit-push")
}

// Other mentions of publication still go through an explicit preview.
var publication = regexp.MustCompile(`(?i)\b(?:push|publish|deliver|merge|approve|post|(?:open|create|make|send) (?:a |the )?(?:pr|pull request))\b`)

func localEditRequest(text string) bool {
	return requestsEdits(text) && !publication.MatchString(strings.Join(strings.Fields(text), " "))
}

// Project follow-ups normally start implementation. Send a review question
// to the same read-only action used by the Inbox's reply field.
var questionIntro = regexp.MustCompile(`(?i)^(?:how|why|what|when|where|which|who|should|explain|describe|show me)\b`)

func asksAboutReview(request string) bool {
	words := strings.Join(strings.Fields(request), " ")
	return !requestsEdits(words) && (strings.HasSuffix(words, "?") || discussionOnly.MatchString(words) || questionIntro.MatchString(editIntro.ReplaceAllString(words, "")))
}

func projectQuestion(i client.Issue, text string) obj {
	return obj{"kind": "review-again", "target": i.Target, "projectId": i.Target.ProjectID, "headSha": i.PR.Head, "url": i.PR.URL, "instructions": text}
}

func canEditReview(i client.Issue) bool {
	return reviewTask(i) && supports(i, "review-edits") && i.Task.State == "delivered" &&
		i.Task.ReviewContext != nil && i.Task.ReviewContext.Kind == "head" && i.Task.ReviewContext.Commit == i.PR.Head &&
		!i.PR.Changed && i.PR.State != "CLOSED" && i.PR.State != "MERGED" &&
		len(i.Task.Paths) == 1 && reviewURL.MatchString(i.PR.URL) && reviewHead.MatchString(i.PR.Head) &&
		cli != nil && slices.Contains(cli.Meta.Commands, "review-edits")
}

func editUnavailable(i client.Issue) string {
	switch {
	case !reviewTask(i):
		return "Choose a completed review."
	case i.PR.State == "CLOSED" || i.PR.State == "MERGED":
		return "This PR is closed. Choose an open PR."
	case i.PR.Changed:
		return "New commits. Choose Review latest commit before editing."
	case i.Task.State != "delivered":
		return "Local edits need a completed review."
	case len(i.Task.Paths) != 1:
		return "Patch only. Use workg workspaces add PATH --name NAME and start a new review."
	case i.Task.ReviewContext == nil || i.Task.ReviewContext.Kind != "head" || i.Task.ReviewContext.Commit != i.PR.Head:
		return "Fetch the PR head in the named checkout and start a new review."
	default:
		return "Read-only review. Check the host version and permissions with workg doctor."
	}
}

func editSource(edit client.Issue) *client.EditSource {
	if edit.Target.ProjectID != "tasks" || edit.Task == nil || edit.Task.Mode != "workflow" {
		return nil
	}
	return edit.Task.EditSource
}

func unfinishedEdit(i client.Issue) bool {
	if editSource(i) == nil || i.Status == "closed" || i.State == "done" {
		return false
	}
	switch i.Task.State {
	case "queued", "working", "decision":
		return true
	}
	return false
}

func fromReview(edit, review client.Issue) bool {
	src := editSource(edit)
	if src == nil || review.PR == nil || review.PR.Head == "" {
		return false
	}
	return src.IssueID == review.Target.IssueID && src.Head == review.PR.Head
}

// A read-only review describes GitHub. If there is one verified result in
// the archive, offer its saved diff separately from starting fresh edits.
func (m model) savedEdit(review client.Issue) (client.Issue, bool) {
	if m.review || m.offline || !reviewTask(review) || review.Target.ProjectID != "tasks" || review.Status == "closed" || review.PR.Changed {
		return client.Issue{}, false
	}
	var saved client.Issue
	for _, edit := range m.s.Issues {
		if !fromReview(edit, review) {
			continue
		}
		if edit.Status != "closed" {
			return client.Issue{}, false
		}
		if edit.Task.State == "verified" {
			if saved.Task != nil {
				return client.Issue{}, false
			}
			saved = edit
		}
	}
	return saved, saved.Task != nil
}

// An edit belongs to a specific review and commit. Never connect cards by
// their titles or by the PR URL alone. With several edits, e steps through
// each open checkout in a stable order and then returns to the review.
func (m model) linkedCard(i client.Issue) (client.Issue, string) {
	if m.review || m.offline || i.Target.ProjectID != "tasks" || i.Task == nil || (i.Status == "closed" && !hasLocalDiff(i)) {
		return client.Issue{}, ""
	}
	review := i
	if src := i.Task.EditSource; src != nil {
		n := slices.IndexFunc(m.s.Issues, func(r client.Issue) bool {
			return r.Target.ProjectID == "tasks" && r.Target.IssueID == src.IssueID
		})
		if n < 0 {
			return client.Issue{}, ""
		}
		review = m.s.Issues[n]
	}
	if !reviewTask(review) || review.Status == "closed" || review.PR.Head == "" {
		return client.Issue{}, ""
	}
	if src := i.Task.EditSource; src != nil && src.Head != review.PR.Head {
		return client.Issue{}, ""
	}
	if i.Status == "closed" {
		return review, "Original review"
	}
	var next client.Issue
	for _, edit := range m.s.Issues {
		if edit.Status == "closed" || !fromReview(edit, review) {
			continue
		}
		if i.Task.EditSource != nil && edit.Target.IssueID <= i.Target.IssueID {
			continue
		}
		if next.Task == nil || edit.Target.IssueID < next.Target.IssueID {
			next = edit
		}
	}
	if next.Task != nil {
		if i.Task.EditSource != nil {
			return next, "Next edit"
		}
		return next, "View edits"
	}
	if i.Task.EditSource != nil {
		return review, "Original review"
	}
	return client.Issue{}, ""
}

// Prefer an existing result to a prefilled edit request. Tab and the
// explicit Local edits menu action remain available for new instructions.
func (m model) editShortcut(i client.Issue) (client.Issue, string) {
	if linked, label := m.linkedCard(i); label != "" {
		return linked, label
	}
	if saved, ok := m.savedEdit(i); ok {
		return saved, "Saved edit"
	}
	return client.Issue{}, ""
}

// Move the selection before loading details or a diff. A refresh or reply
// must always target the checkout shown in the reading pane.
func (m *model) focusLinkedCard(linked client.Issue) tea.Cmd {
	m.selected, m.scroll, m.notice = linked.Target.Ref(), 0, ""
	m.detail = detail{}
	if linked.Status == "closed" {
		m.archive = true
	}
	if !slices.ContainsFunc(m.rows(), func(row client.Issue) bool { return row.Target.Ref() == m.selected }) {
		m.query, m.attention = "", false
	}
	return m.focusIssue()
}

// When there are no edits to open, e offers a preview. The ordinary reply
// field makes Enter's effect visible as the operator types.
func (m model) startsEdits(i client.Issue) bool {
	return (m.feedback || m.editing == "follow-up" && reviewTask(i)) && hasLocalEdits(i) &&
		(localEditRequest(m.draft) || canPushEdits() && reviewPushRequest(m.draft))
}

func (m model) offeringEdits(i client.Issue) bool {
	return m.editing == "review-edits" || m.editing == "follow-up" && canSuggest(i) ||
		(m.feedback || m.editing == "follow-up" && reviewTask(i)) && requestsEdits(m.draft)
}

func priorEditRequest(i client.Issue, d detail) string {
	if i.Target == d.Issue.Target && len(d.Turns) > 1 {
		last := d.Turns[len(d.Turns)-1]
		if request := val(last, "input"); requestsEdits(request) && val(last, "headSha") == i.PR.Head {
			return request
		}
	}
	return ""
}

type editPreview struct {
	choice taskChoice
	err    error
	start  bool
}

func (m *model) beginReviewEdits(i client.Issue) tea.Cmd {
	m.editing = "review-edits"
	m.editChoice = nil
	if _, saved := m.savedEdit(i); saved {
		m.draft, m.draftCursor, m.notice = "", 0, ""
		return nil
	}
	if i.Target != m.detail.Issue.Target {
		// A fast 'e' can arrive before the cursor's debounced read.
		cmd := m.load()
		m.editPrefill = m.pending
		if m.editPrefill != nil {
			m.busy = true
			m.notice = "Reading the last request…"
		}
		return cmd
	}
	m.draft = priorEditRequest(i, m.detail)
	m.draftCursor = utf8.RuneCountInString(m.draft)
	m.notice = ""
	if m.draft != "" {
		return m.previewEdits(i, strings.TrimSpace(m.draft))
	}
	return nil
}

func (m *model) previewEdits(i client.Issue, request string) tea.Cmd {
	if !hasLocalEdits(i) {
		m.notice = editUnavailable(i) + " Nothing started."
		return nil
	}
	start := m.startsEdits(i)
	if canSuggest(i) {
		m.editing, m.feedback = "follow-up", false
		c := projectEditChoice(i, request)
		if start {
			return m.startEdits(c)
		}
		m.showEditChoice(c)
		return nil
	}
	m.editing = "review-edits"
	m.busy = true
	m.notice = "Checking the reviewed commit…"
	return func() tea.Msg {
		choice, err := reviewEditChoice(i, request)
		return editPreview{choice, err, start}
	}
}

func (m *model) startEdits(c taskChoice) tea.Cmd {
	m.busy = true
	m.notice = "Starting local edits…"
	if m.editChoice == nil && canPushEdits() && reviewPushRequest(m.draft) {
		c.Action["pushReviewedHead"] = m.bound.PR.Head
		m.notice = "Starting edits · push after checks and review…"
	}
	if m.s.Demo {
		return func() tea.Msg { return sent{obj{"state": "applied", "summary": "Sample saved"}, nil} }
	}
	return sendReview(c.Action)
}

func (m *model) showEditChoice(c taskChoice) {
	m.editChoice = &c
	m.scroll = 0
	m.notice = "Preview only · no edits started"
}

func projectEditChoice(i client.Issue, request string) taskChoice {
	return taskChoice{Location: i.Target.Ref(), Action: obj{"kind": "follow-up", "target": i.Target, "instructions": request}}
}

func reviewEditChoice(i client.Issue, request string) (taskChoice, error) {
	if strings.TrimSpace(request) == "" {
		return taskChoice{}, fail(2, "Describe the changes to make.")
	}
	if canSuggest(i) && supports(i, "follow-up") {
		return projectEditChoice(i, request), nil
	}
	if !canEditReview(i) {
		return taskChoice{}, fail(4, editUnavailable(i))
	}
	var plans taskPlans
	err := cli.Post(ctx, "/task-plans", obj{"hostId": cli.Meta.HostID, "reviewTarget": i.Target, "description": request}, &plans)
	if err != nil {
		return taskChoice{}, err
	}
	if plans.HostID != cli.Meta.HostID || len(plans.Choices) != 1 || plans.Via != "" || !matchesEdit(plans.Choices[0], i, request) {
		return taskChoice{}, fail(4, "The review or checkout changed. Preview again.")
	}
	return plans.Choices[0], nil
}

func hasLocalEdits(i client.Issue) bool {
	return canEditReview(i) || canSuggest(i) && supports(i, "follow-up")
}

func (m model) validEdit(i client.Issue) bool {
	if m.editChoice == nil || i.Target != m.bound.Target || i.PR == nil || m.bound.PR == nil || i.PR.Head != m.bound.PR.Head || i.PR.URL != m.bound.PR.URL {
		return false
	}
	request := strings.TrimSpace(m.draft)
	if canSuggest(i) {
		a := m.editChoice.Action
		target, ok := a["target"].(client.Target)
		return ok && target == i.Target && supports(i, "follow-up") && a["kind"] == "follow-up" && a["instructions"] == request && a["pushReviewedHead"] == nil
	}
	return matchesEdit(*m.editChoice, i, request)
}

func matchesEdit(c taskChoice, i client.Issue, request string) bool {
	a := c.Action
	t, _ := a["target"].(obj)
	return canEditReview(i) && a["kind"] == "review-edits" && a["pushReviewedHead"] == nil && a["url"] == i.PR.URL && a["headSha"] == i.PR.Head &&
		a["instructions"] == request && t["projectId"] == i.Target.ProjectID && t["issueId"] == i.Target.IssueID && t["version"] == i.Target.Version &&
		c.Location == i.Task.Paths[0] && val(a, "workspaceVersion") != ""
}

func (m model) editPreviewLines(w int) []string {
	i := m.bound
	lines := []string{accent.Render("Start local edits?")}
	lines = append(lines, wrap(prLabel(i.PR)+" · "+i.PR.Head[:min(8, len(i.PR.Head))], w)...)
	lines = append(lines, "", accent.Render("Request"))
	lines = append(lines, wrap(m.draft, w)...)
	if canSuggest(i) {
		lines = append(lines, "", accent.Render("Project worktree"))
		lines = append(lines, wrap("Continue on "+i.Target.Ref()+" with project checks and independent review.", w)...)
		lines = append(lines, "")
		lines = append(lines, wrap("An explicit push request can update this PR after verification.", w)...)
		return lines
	}
	lines = append(lines, "", accent.Render("Separate checkout"))
	lines = append(lines, wrap("Copy the reviewed commit from "+m.editChoice.Location, w)...)
	lines = append(lines, "")
	lines = append(lines, wrap("Use the saved findings, run checks and get an independent review.", w)...)
	lines = append(lines, wrap("No push or PR.", w)...)
	return lines
}

// fix already starts work for a project PR. A review task needs the host's
// separate checkout plan instead of another message to its read-only worker.
func fixReview(i client.Issue, args []string, direct bool) error {
	d, err := fetchDetail(ctx, i.Target, false)
	if err != nil {
		return err
	}
	if d.Issue.Target != i.Target {
		return fail(4, "Review changed. Refresh the issue.")
	}
	const allFindings = "Address each review finding and run checks. Do not merge, approve or post public comments."
	request := allFindings
	if len(args) > 0 {
		request, err = input(args, "Local edits")
		if err != nil {
			return err
		}
		request = strings.TrimSpace(request)
		if request == "" {
			return fail(2, "Describe the changes to make.")
		}
	} else if reviewTask(i) {
		if saved := priorEditRequest(i, d); saved != "" {
			request = saved
		}
	}
	var action obj
	var preview string
	location := i.Target.Ref()
	if reviewTask(i) {
		choice, err := reviewEditChoice(i, request)
		if err != nil {
			return err
		}
		action, location = choice.Action, choice.Location
		preview = prLabel(i.PR) + " · " + i.PR.Head[:8] + "\n" + request + "\nSeparate checkout from " + choice.Location + "\nLocal checks and independent review. No push or PR."
	} else {
		if d.Review == "" || i.PR != nil && i.PR.Changed {
			return fail(4, "No current review findings")
		}
		action = projectEditChoice(i, request).Action
		preview = d.Review + "\n" + request
	}
	if direct && canPushEdits() && reviewPushRequest(request) {
		action["pushReviewedHead"] = i.PR.Head
		preview = prLabel(i.PR) + " · " + i.PR.Head[:min(8, len(i.PR.Head))] + "\n" + request + "\nPush to this PR after checks and independent review."
	}
	if opt.preview {
		return listResult(obj{"hostId": cli.Meta.HostID, "action": action, "location": location}, preview)
	}
	if !direct && !confirm(preview+"\nStart work?") {
		return fail(2, "Fix cancelled. Use --preview to inspect or --yes to confirm.")
	}
	return send(envelope(action))
}
