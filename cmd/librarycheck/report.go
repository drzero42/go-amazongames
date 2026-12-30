package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	amazongames "github.com/drzero42/go-amazongames"
)

// The report is posted in public by the player whose account was read, so
// nothing of Amazon's reaches it unchecked:
//
//   - A field name is printed only when it is a plain name (safeKey).
//   - A value is printed only for a field with few different values that many
//     entitlements carry (showsValues), and only when it is a short word,
//     true, false, null or a small number that names nothing of the account
//     (report.safeValue). Anything else is printed as its shape, such as
//     "text of 36 characters".
//   - A token of a further page is never kept, and no error text of Amazon's
//     is printed, only its kind, status and code (errorKind).

// The limits a field must keep for its values to be printed.
const (
	// maxValues is how many different values a field may have.
	maxValues = 10
	// minCarriers is how many entitlements must carry the field. A field on a
	// few entitlements could hold what tells them apart, such as a title.
	minCarriers = 20
	// minPerValue is how often a value must occur on average.
	minPerValue = 5
)

// plainName matches what Amazon names an error or a refusal with.
var plainName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.#:-]{0,119}$`)

// plainKey matches a field name that is a name, and longDigits what makes
// one look like an id after all.
var (
	plainKey   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,39}$`)
	longDigits = regexp.MustCompile(`[0-9]{4}`)
)

// safeKey returns a field's name, or a stand-in when the name could be an id
// or anything else that is no plain name.
func safeKey(name string) string {
	if !plainKey.MatchString(name) || longDigits.MatchString(name) {
		return "<a name that is not printed>"
	}
	return name
}

// shape describes a JSON value without its content.
func shape(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "nothing"
	}
	switch raw[0] {
	case '{':
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return "an object"
		}
		return fmt.Sprintf("object of %d fields", len(fields))
	case '[':
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return "a list"
		}
		return fmt.Sprintf("list of %d", len(list))
	case '"':
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return "text"
		}
		return fmt.Sprintf("text of %d characters", len([]rune(text)))
	case 't', 'f':
		return "true or false"
	case 'n':
		return "null"
	default:
		return numberShape(string(raw))
	}
}

// numberShape describes a number by how many digits it has: a date in
// seconds has ten, one in milliseconds thirteen.
func numberShape(literal string) string {
	digits := strings.TrimPrefix(literal, "-")
	if strings.ContainsAny(digits, ".eE") {
		return "a number with a fraction"
	}
	return fmt.Sprintf("number of %d digits", len(digits))
}

// value is one scalar a field held.
type value struct {
	kind string // "text", "number", "true or false" or "null"
	text string
}

// fieldStats is what the entitlements held in one field.
type fieldStats struct {
	// carriers is how many entitlements have the field, and occurrences how
	// often it occurs: more than once in an entitlement when it is in a list.
	carriers    int
	occurrences int
	kinds       map[string]bool
	values      map[value]int
}

// fields are the fields of a number of entitlements, by their path: a.b for
// b in the object a, and a[] for what the list a holds.
type fields map[string]*fieldStats

// add reads the fields of one entitlement.
func (f fields) add(entitlement json.RawMessage) {
	dec := json.NewDecoder(bytes.NewReader(entitlement))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return
	}
	object, ok := v.(map[string]any)
	if !ok {
		return
	}
	carried := map[string]bool{}
	for name, child := range object {
		f.walk(safeKey(name), child, carried)
	}
	for path := range carried {
		f[path].carriers++
	}
}

func (f fields) walk(path string, v any, carried map[string]bool) {
	st := f[path]
	if st == nil {
		st = &fieldStats{kinds: map[string]bool{}, values: map[value]int{}}
		f[path] = st
	}
	carried[path] = true
	st.occurrences++
	switch v := v.(type) {
	case map[string]any:
		st.kinds["object"] = true
		for name, child := range v {
			f.walk(path+"."+safeKey(name), child, carried)
		}
	case []any:
		st.kinds["list"] = true
		for _, child := range v {
			f.walk(path+"[]", child, carried)
		}
	case string:
		st.kinds["text"] = true
		st.values[value{"text", v}]++
	case json.Number:
		st.kinds["number"] = true
		st.values[value{"number", v.String()}]++
	case bool:
		st.kinds["true or false"] = true
		st.values[value{"true or false", fmt.Sprint(v)}]++
	case nil:
		st.kinds["null"] = true
		st.values[value{"null", "null"}]++
	}
}

// showsValues says whether a field's values may be printed at all.
func (st *fieldStats) showsValues() bool {
	n := len(st.values)
	return n > 0 && n <= maxValues && st.carriers >= minCarriers && st.occurrences >= minPerValue*n
}

// report collects what the run found and prints it at the end.
type report struct {
	// secrets are what names the account, in lower case. No value that
	// holds one of them is printed.
	secrets []string
	text    bytes.Buffer
	// libraryFields are the fields of the library's entitlements.
	libraryFields fields
}

// secretsOf returns what a sign-in holds that names the account or the
// device.
func secretsOf(s amazongames.SignIn) []string {
	candidates := []string{s.Name, s.GivenName, s.AccountID, s.UserID, s.DeviceSerial}
	candidates = append(candidates, strings.Fields(s.Name)...)
	for _, id := range []string{s.AccountID, s.UserID} {
		candidates = append(candidates, id[strings.LastIndex(id, ".")+1:])
	}
	var secrets []string
	for _, c := range candidates {
		// Shorter than this, a secret would hide values it has nothing to
		// do with.
		if c = strings.ToLower(strings.TrimSpace(c)); len(c) >= 3 && !slices.Contains(secrets, c) {
			secrets = append(secrets, c)
		}
	}
	return secrets
}

// safeValue returns a value as the report may print it: itself when it is
// harmless, its shape otherwise.
func (r *report) safeValue(v value) string {
	switch v.kind {
	case "null", "true or false":
		return v.text
	case "number":
		if len(strings.TrimPrefix(v.text, "-")) <= 3 && !strings.ContainsAny(v.text, ".eE") {
			return v.text
		}
		return numberShape(v.text)
	}
	if v.text == "" {
		return `""`
	}
	if r.plainWord(v.text) {
		return v.text
	}
	return fmt.Sprintf("text of %d characters", len([]rune(v.text)))
}

// plainWord says whether a text is a short word or two, such as a type or a
// language, and holds nothing that names the account.
func (r *report) plainWord(text string) bool {
	if len(text) > 24 {
		return false
	}
	digits := 0
	for _, c := range text {
		switch {
		case c > unicode.MaxASCII:
			return false
		case unicode.IsLetter(c), strings.ContainsRune(" _-./", c):
		case unicode.IsDigit(c):
			digits++
		default:
			return false
		}
	}
	if digits > 2 {
		return false
	}
	lower := strings.ToLower(text)
	for _, secret := range r.secrets {
		if strings.Contains(lower, secret) {
			return false
		}
	}
	return true
}

// line adds one line to the report.
func (r *report) line(format string, args ...any) {
	fmt.Fprintf(&r.text, format+"\n", args...)
}

// print writes the report.
func (r *report) print(out io.Writer) {
	// What cannot be written to the terminal has nowhere else to go.
	_, _ = out.Write(r.text.Bytes()) //nolint:errcheck
}

// library reports on the library call: what the client made of it, and what
// Amazon answered page by page.
func (r *report) library(library []amazongames.Entitlement, err error, pages []answer) {
	r.line("THE LIBRARY")
	if err != nil {
		r.line("The client's library call FAILED: %s", errorKind(err))
	} else {
		ids, products := map[string]bool{}, map[string]bool{}
		for _, e := range library {
			ids[e.ID] = true
			products[e.Product.ID] = true
		}
		r.line("The client's library call succeeded: %d entitlements, %d different entitlement ids, %d different products.",
			len(library), len(ids), len(products))
	}
	r.line("Amazon's answers: %d", len(pages))
	r.libraryFields = fields{}
	total := 0
	for i, a := range pages {
		r.line("  %d: %s", i+1, describeAnswer(a))
		for _, e := range a.entitlements {
			r.libraryFields.add(e)
		}
		total += len(a.entitlements)
	}
	r.line("")
	r.line("WHAT AN ENTITLEMENT HOLDS (from the %d entitlements in those answers)", total)
	r.fieldLines(r.libraryFields, nil, total)
	r.line("")
}

// describeAnswer says what one answer was, without its content.
func describeAnswer(a answer) string {
	parts := []string{fmt.Sprintf("status %d", a.status)}
	if a.contentType == "" {
		parts = append(parts, "no content type")
	} else if plainName.MatchString(strings.NewReplacer("/", ".", ";", ".", " ", "", "=", ".").Replace(a.contentType)) {
		parts = append(parts, a.contentType)
	}
	switch {
	case !a.isJSON:
		parts = append(parts, "the body is no JSON object")
	case a.hasList:
		parts = append(parts, fmt.Sprintf("%d entitlements", len(a.entitlements)), a.further)
	default:
		parts = append(parts, "no list of entitlements")
	}
	if a.errorType != "" {
		parts = append(parts, "__type "+a.errorType)
	}
	if a.isJSON {
		sorted := slices.Clone(a.fields)
		sort.Strings(sorted)
		parts = append(parts, "fields: "+strings.Join(sorted, ", "))
	}
	return strings.Join(parts, "; ")
}

// fieldLines prints one line for each field in f that known does not have.
func (r *report) fieldLines(f, known fields, total int) {
	paths := make([]string, 0, len(f))
	for path := range f {
		if known[path] == nil {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		r.line("  none")
		return
	}
	for _, path := range paths {
		st := f[path]
		kinds := make([]string, 0, len(st.kinds))
		for kind := range st.kinds {
			kinds = append(kinds, kind)
		}
		sort.Strings(kinds)
		line := fmt.Sprintf("  %s: in %d of %d; %s", path, st.carriers, total, strings.Join(kinds, " or "))
		if len(st.values) > 0 {
			line += "; " + r.values(st)
		}
		r.line("%s", line)
	}
}

// values describes the values of a field: each of them when the field may
// show its values, and how many there are otherwise.
func (r *report) values(st *fieldStats) string {
	if !st.showsValues() {
		return fmt.Sprintf("%d different values", len(st.values))
	}
	counts := map[string]int{}
	for v, n := range st.values {
		counts[r.safeValue(v)] += n
	}
	shown := make([]string, 0, len(counts))
	for text := range counts {
		shown = append(shown, text)
	}
	sort.Slice(shown, func(i, j int) bool {
		if counts[shown[i]] != counts[shown[j]] {
			return counts[shown[i]] > counts[shown[j]]
		}
		return shown[i] < shown[j]
	})
	for i, text := range shown {
		shown[i] = fmt.Sprintf("%s x%d", text, counts[text])
	}
	return strings.Join(shown, ", ")
}

// since reports on one "what changed since" question. owned are the
// products of the library read at the start.
func (r *report) since(sa sinceAnswer, owned map[string]bool) {
	r.line("SINCE %s", strings.ToUpper(sa.label[:1])+sa.label[1:])
	got := fields{}
	total, inLibrary := 0, 0
	for i, a := range sa.pages {
		r.line("  %d: %s", i+1, describeAnswer(a))
		for _, raw := range a.entitlements {
			got.add(raw)
			total++
			var e amazongames.Entitlement
			if json.Unmarshal(raw, &e) == nil && owned[e.Product.ID] {
				inLibrary++
			}
		}
	}
	if sa.stopped != "" {
		r.line("  Stopped: %s.", sa.stopped)
	}
	r.line("  Entitlements: %d. In the library read at the start: %d. Not in it: %d.", total, inLibrary, total-inLibrary)
	if total > 0 {
		r.line("  Fields of these entitlements that the library's do not have:")
		r.fieldLines(got, r.libraryFields, total)
	}
	r.line("")
}

// errorKind names an error by its kind, and by the status and code Amazon
// answered with. It never prints the error's text, which can hold the start
// of what Amazon sent.
func errorKind(err error) string {
	if errors.Is(err, context.Canceled) {
		return "the run was interrupted"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "it took too long"
	}
	var parts []string
	for _, k := range []struct {
		kind amazongames.Sentinel
		name string
	}{
		{amazongames.ErrNoCode, "ErrNoCode"},
		{amazongames.ErrCodeRefused, "ErrCodeRefused"},
		{amazongames.ErrSignInAgain, "ErrSignInAgain"},
		{amazongames.ErrUnauthorized, "ErrUnauthorized"},
		{amazongames.ErrRateLimited, "ErrRateLimited"},
		{amazongames.ErrUnreachable, "ErrUnreachable"},
		{amazongames.ErrUnexpectedAnswer, "ErrUnexpectedAnswer"},
	} {
		if errors.Is(err, k.kind) {
			parts = append(parts, k.name)
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "an error of no kind the client names")
	}
	var answered *amazongames.Error
	if errors.As(err, &answered) {
		parts = append(parts, fmt.Sprintf("the %s service answered %d", answered.Service, answered.Status))
		if plainName.MatchString(answered.Code) {
			parts = append(parts, "code "+answered.Code)
		}
	}
	return strings.Join(parts, ", ")
}
