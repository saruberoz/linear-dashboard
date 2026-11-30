package report

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// NormalizeLabel lower-cases a label and drops everything except a–z and 0–9,
// so "B2B Non Group", "b2b-ng" and " B2B NG " compare equal to their aliases.
func NormalizeLabel(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SegmentOf returns the segment key a label name means, or "" if none.
func SegmentOf(labelName string) string {
	n := NormalizeLabel(labelName)
	for _, s := range Segments {
		for _, a := range s.aliases {
			if n == a {
				return s.Key
			}
		}
	}
	return ""
}

// SegmentsOf returns the distinct segment keys among label names, in canonical order.
func SegmentsOf(labelNames []string) []string {
	found := map[string]bool{}
	for _, n := range labelNames {
		if k := SegmentOf(n); k != "" {
			found[k] = true
		}
	}
	out := []string{}
	for _, s := range Segments {
		if found[s.Key] {
			out = append(out, s.Key)
		}
	}
	return out
}

// SegmentLabel returns the display label of a segment key.
func SegmentLabel(key string) string {
	for _, s := range Segments {
		if s.Key == key {
			return s.Label
		}
	}
	return key
}

// IgnoredInitiativeKeywords mark initiatives that are not approved yet. An
// initiative whose name has one of these words is hidden like sprints and buckets.
var IgnoredInitiativeKeywords = []string{"DRAFT"}

// IgnoredTaskKeywords mark tasks that are not delivery work. A task whose title
// has one of these words is left out of the dashboard entirely.
var IgnoredTaskKeywords = []string{
	"Meeting", "Meetings", "Meet",
	"DISCUSS", "DISCUSSION",
	"RECAP",
	"Check",
	"Asses Issue", "Assess", "Assessment",
	"OS_Data",
}

var (
	visibleInitiative = regexp.MustCompile(`(?i)^\s*\[\s*(w|ws)\s*\]`)
	ignoredInitiative = wholeWords(IgnoredInitiativeKeywords)
	ignoredTask       = wholeWords(IgnoredTaskKeywords)
)

// wholeWords matches any of the words, ignoring case, when no letter or digit
// touches either end, so "Check" matches "[Check] QRIS" but not "Checkout".
func wholeWords(words []string) *regexp.Regexp {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?i)(^|[^\pL\pN])(` + strings.Join(quoted, "|") + `)($|[^\pL\pN])`)
}

// IsVisibleInitiative reports whether an initiative is shown: its name starts
// with [W] or [WS], ignoring case and spaces, and has none of
// IgnoredInitiativeKeywords. Sprints, buckets and drafts are hidden.
func IsVisibleInitiative(name string) bool {
	return visibleInitiative.MatchString(name) && !ignoredInitiative.MatchString(name)
}

// IsIgnoredTask reports whether a task's title has one of IgnoredTaskKeywords.
func IsIgnoredTask(title string) bool { return ignoredTask.MatchString(title) }

// Bucket maps a Linear state type to a status bucket. "duplicate" counts as canceled.
func Bucket(stateType string) string {
	switch stateType {
	case "completed":
		return StatusDone
	case "started":
		return StatusInProgress
	case "canceled", "duplicate":
		return StatusCanceled
	default: // backlog, unstarted, triage
		return StatusNotStarted
	}
}

// Derive computes the tree-dependent fields of every task. It must run over the
// complete set of tasks fetched in one sync, never a date-filtered subset, so a
// sub-task whose estimated parent falls outside a date range still counts as 0.
//
// Effort comes from the highest estimate in a task tree, so a parent and its
// sub-tasks are never both counted. A task counts its own estimate unless an
// estimated, non-canceled task exists anywhere above it; then it counts 0.
// Canceled tasks count 0. A task is "missing an estimate" when it has none, is
// not canceled, its team uses estimates, and no estimated, non-canceled task
// sits above or below it. Ignored tasks (IsIgnoredTask) count 0 and never hide
// the estimates of tasks above or below them.
func Derive(tasks []Task, teams map[string]Team, labels map[string]Label) {
	children := map[string][]int{}
	index := map[string]int{}
	for i := range tasks {
		index[tasks[i].ID] = i
		if p := tasks[i].ParentID; p != "" {
			children[p] = append(children[p], i)
		}
	}
	estimated := func(t *Task) bool {
		return t.Estimate != nil && t.Status() != StatusCanceled && !IsIgnoredTask(t.Title)
	}
	above := make([]int8, len(tasks)) // 0 unknown, 1 false, 2 true, 3 visiting
	var hasEstimatedAncestor func(i int) bool
	hasEstimatedAncestor = func(i int) bool {
		switch above[i] {
		case 1:
			return false
		case 2:
			return true
		case 3: // cycle: treat as no ancestors
			return false
		}
		above[i] = 3
		r := false
		if p, ok := index[tasks[i].ParentID]; ok {
			r = estimated(&tasks[p]) || hasEstimatedAncestor(p)
		}
		above[i] = 1
		if r {
			above[i] = 2
		}
		return r
	}
	below := make([]int8, len(tasks))
	var hasEstimatedDescendant func(i int) bool
	hasEstimatedDescendant = func(i int) bool {
		switch below[i] {
		case 1:
			return false
		case 2:
			return true
		case 3: // cycle: treat as no descendants
			return false
		}
		below[i] = 3
		r := false
		for _, c := range children[tasks[i].ID] {
			if estimated(&tasks[c]) || hasEstimatedDescendant(c) {
				r = true
				break
			}
		}
		below[i] = 1
		if r {
			below[i] = 2
		}
		return r
	}
	for i := range tasks {
		t := &tasks[i]
		t.HasEstimatedAncestor = hasEstimatedAncestor(i)
		canceled := t.Status() == StatusCanceled
		ignored := IsIgnoredTask(t.Title)
		switch {
		case canceled || ignored || t.HasEstimatedAncestor || t.Estimate == nil:
			t.EffectivePts = 0
		default:
			t.EffectivePts = *t.Estimate
		}
		t.MissingEstimate = t.Estimate == nil && !canceled && !ignored &&
			teams[t.TeamID].EstimationType != "notUsed" && !t.HasEstimatedAncestor && !hasEstimatedDescendant(i)
		names := make([]string, 0, len(t.LabelIDs))
		for _, id := range t.LabelIDs {
			names = append(names, labels[id].Name)
		}
		t.TaskSegments = SegmentsOf(names)
	}
}

// Range is an inclusive date range in a time zone, stored as [start, end).
// Now is when the report is asked for: open, started tasks count in the range
// that contains it.
type Range struct {
	From, To   string
	Start, End time.Time
	Now        time.Time
}

// ParseRange parses "YYYY-MM-DD" bounds in loc, for a report asked for at now.
func ParseRange(from, to string, loc *time.Location, now time.Time) (Range, error) {
	f, err := time.ParseInLocation("2006-01-02", from, loc)
	if err != nil {
		return Range{}, fmt.Errorf("invalid from date %q: %w", from, err)
	}
	t, err := time.ParseInLocation("2006-01-02", to, loc)
	if err != nil {
		return Range{}, fmt.Errorf("invalid to date %q: %w", to, err)
	}
	if t.Before(f) {
		return Range{}, fmt.Errorf("to date %s is before from date %s", to, from)
	}
	return Range{From: from, To: to, Start: f, End: t.AddDate(0, 0, 1), Now: now}, nil
}

func (r Range) contains(ts *time.Time) bool {
	return ts != nil && !ts.Before(r.Start) && ts.Before(r.End)
}

// InRange reports whether a task counts in the range. Each task counts in
// exactly one range, so adjacent ranges add up: a completed or canceled task
// where it was closed, an open started task in the range that contains now,
// and a task not yet started where it was created.
func (r Range) InRange(t *Task) bool {
	switch {
	case t.CompletedAt != nil:
		return r.contains(t.CompletedAt)
	case t.CanceledAt != nil:
		return r.contains(t.CanceledAt)
	case t.StartedAt != nil:
		return r.contains(&r.Now)
	default:
		return r.contains(&t.CreatedAt)
	}
}
