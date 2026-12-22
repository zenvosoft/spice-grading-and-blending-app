package handlers

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/spice-grading-and-blending-app/internal/domain"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/fault"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/store"
	"zenvosoft.com/spice-grading-and-blending-app/internal/platform/web"
)

// field is one control of a form page. A, B and C are HTML attributes.
type field struct {
	Name, Label, Kind string // Kind: an input type, or choose, area, check, head
	Options           []web.Option
	A, B, C           string
}

// formPage is an add or edit page drawn by the template "form".
type formPage struct {
	F                          *web.Form
	Title, Action, Back, Label string
	Hint                       string
	Fields                     []field
}

func (p formPage) show(c *web.Ctx) error {
	if p.F.OK() {
		return c.Render("form", p.Title, p)
	}
	return c.RenderInvalid("form", p.Title, p)
}

// submit saves a form that was read without errors, or shows it again.
func submit(c *web.Ctx, f *web.Form, page func(*web.Form) (formPage, error), save func() (to, done string, err error)) error {
	if f.OK() {
		to, done, err := save()
		if err == nil {
			return c.Redirect(to, "ok", done)
		}
		if !f.Absorb(err) {
			return err
		}
	}
	p, err := page(f)
	if err != nil {
		return err
	}
	return p.show(c)
}

// formFault turns the errors of a small form without its own page into one
// message, which is shown on the page the form came from.
func formFault(f *web.Form) error {
	if f.OK() {
		return nil
	}
	messages := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		messages = append(messages, m)
	}
	slices.Sort(messages)
	return fault.Invalid("", "%s", messages[0])
}

// act runs a change on the record in the address and returns to page.
func act(c *web.Ctx, page, done string, change func(id int64) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := change(id); err != nil {
		return err
	}
	return c.Redirect(fmt.Sprintf(page, id), "ok", done)
}

// withReason runs a change that needs a written reason.
func withReason(c *web.Ctx, page, done string, change func(id int64, reason string) error) error {
	f := c.Form()
	reason := f.Text("reason", "Reason", 200, true)
	if err := formFault(f); err != nil {
		return err
	}
	return act(c, page, done, func(id int64) error { return change(id, reason) })
}

// lineID reads the {line} path value.
func lineID(c *web.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.R.PathValue("line"), 10, 64)
	if err != nil || id < 1 {
		return 0, store.ErrNotFound
	}
	return id, nil
}

// queryID reads a record ID from the address, or 0.
func queryID(c *web.Ctx, name string) int64 {
	id, err := strconv.ParseInt(c.Query(name), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// queryDate reads a local calendar date from the address, or the zero time.
func queryDate(c *web.Ctx, name string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", c.Query(name), time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// dayAfter turns an inclusive end date into an exclusive limit.
func dayAfter(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.AddDate(0, 0, 1)
}

// period reads from and to, defaulting to the last 30 days. Both are dates.
func period(c *web.Ctx) (from, to time.Time) {
	if to = queryDate(c, "to"); to.IsZero() {
		to = domain.Today()
	}
	if from = queryDate(c, "from"); from.IsZero() {
		from = to.AddDate(0, 0, -29)
	}
	return from, to
}

// queryForm fills the filter form of a list from the address.
func queryForm(c *web.Ctx, names ...string) *web.Form {
	values := map[string]string{}
	for _, n := range names {
		values[n] = c.Query(n)
	}
	return web.NewForm(values)
}

func exportLink(c *web.Ctx, path string) string {
	if c.R.URL.RawQuery == "" {
		return path
	}
	return path + "?" + c.R.URL.RawQuery
}

func whole[T int | int64](n T) string { return strconv.FormatInt(int64(n), 10) }

func fixed(v float64, digits int) string { return strconv.FormatFloat(v+1e-9, 'f', digits, 64) }

func text(v []string) string { return strings.Join(v, ", ") }

func options(values []string) []web.Option {
	out := make([]web.Option, 0, len(values))
	for _, v := range values {
		out = append(out, web.Option{Value: v, Label: v})
	}
	return out
}

func number(name, label string, attrs ...string) field {
	f := field{Name: name, Label: label, Kind: "number", A: "step=any", B: "min=0"}
	if len(attrs) > 0 {
		f.C = attrs[0]
	}
	return f
}
