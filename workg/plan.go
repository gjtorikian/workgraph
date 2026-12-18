package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Tab opens the plan reply box. Only a full, unconditional approval is
// equivalent to the separate Approve plan action.
func approvesPlan(text string) bool {
	value := strings.ToLower(strings.Join(strings.Fields(text), " "))
	switch strings.TrimRight(value, ".!") {
	case "approve", "approved", "approve plan", "approve the plan", "approve this plan", "yes", "lgtm", "go for it", "looks good", "looks good, go for it", "plan looks good", "plan looks good, go for it":
		return true
	}
	return false
}

// Pi saves a structured plan alongside execution metadata. Decode only the
// fields a person needs to read. The wire record and plan ID stay untouched.
type savedPlan struct {
	Summary, Description, AcceptanceCriteria string
	Steps                                    []struct {
		Description, Rationale string
		Targets                []string
	}
	FoldedSteps int
	Risks       []string
}

func parsePlan(raw string) (savedPlan, bool) {
	var plan savedPlan
	ok := json.Unmarshal([]byte(raw), &plan) == nil && len(plan.Steps) > 0
	return plan, ok
}

func (p savedPlan) label() string {
	n := len(p.Steps) + max(0, p.FoldedSteps)
	if n == 0 {
		return "Plan"
	}
	if n == 1 {
		return "Plan · 1 step"
	}
	return fmt.Sprintf("Plan · %d steps", n)
}

func planText(raw string) string {
	raw = strings.TrimSpace(raw)
	p, ok := parsePlan(raw)
	if !ok {
		if strings.HasPrefix(raw, "{") || raw == "Unreadable plan" {
			return "The saved plan is incomplete or unreadable. Inspect the record with workg --json show REF."
		}
		return raw // older hosts may supply plain text or Markdown
	}
	var out, details strings.Builder
	shortened := false
	clean := func(v string) string {
		if strings.HasSuffix(v, "…[truncated]") {
			shortened = true
			v = strings.TrimSuffix(v, "[truncated]")
		}
		return flat(v)
	}
	goal := p.Description
	if goal == "" && !strings.HasSuffix(p.Summary, "…[truncated]") {
		goal = p.Summary
	}
	for j, step := range p.Steps {
		desc := clean(step.Description)
		title, _, more := strings.Cut(desc, ". ")
		if more {
			title += "."
		}
		title = ansi.Truncate(title, 96, "…")
		fmt.Fprintf(&out, "%d. %s\n", j+1, title)
		if title == desc && step.Rationale == "" && len(step.Targets) == 0 {
			continue
		}
		fmt.Fprintf(&details, "\n\n### Step %d\n\n%s", j+1, desc)
		if step.Rationale != "" {
			fmt.Fprintf(&details, "\n\n**Why**  %s", clean(step.Rationale))
		}
		if len(step.Targets) > 0 {
			files := make([]string, len(step.Targets))
			for n, path := range step.Targets {
				files[n] = clean(path)
			}
			fmt.Fprintf(&details, "\n\n**Targets**  %s", strings.Join(files, ", "))
		}
	}
	if p.FoldedSteps > 0 {
		fmt.Fprintf(&out, "\nPi omitted %d additional steps from the saved plan.\n", p.FoldedSteps)
	}
	if goal != "" {
		fmt.Fprintf(&out, "\n### Goal\n\n%s\n", clean(goal))
	}
	if p.AcceptanceCriteria != "" {
		fmt.Fprintf(&out, "\n### Proposed acceptance criteria\n\n%s\n", clean(p.AcceptanceCriteria))
	}
	if len(p.Risks) > 0 {
		out.WriteString("\n### Risks\n\n")
		for _, risk := range p.Risks {
			fmt.Fprintf(&out, "- %s\n", clean(risk))
		}
	}
	text := strings.TrimSpace(out.String() + details.String())
	if shortened {
		text = "Pi shortened some details when saving this plan.\n\n" + text
	}
	return text
}
