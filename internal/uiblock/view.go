package uiblock

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/D-Modem/go-ibmterm"

	"github.com/D-Modem/bbs/internal/bbs"
	"github.com/D-Modem/bbs/internal/screens"
	"github.com/D-Modem/bbs/internal/view"
)

// The shared screens (internal/app) drawn on a 3270: screens of fields,
// PF keys to act.

var toneColors = map[view.Tone]ibmterm.Color{view.Plain: ibmterm.Green, view.Dim: ibmterm.Blue,
	view.Bright: ibmterm.White, view.Good: ibmterm.Green, view.Bad: ibmterm.Red, view.Warn: ibmterm.Yellow}

var pfAIDs = map[ibmterm.Key]int{ibmterm.KeyF1: 1, ibmterm.KeyF2: 2, ibmterm.KeyF3: 3, ibmterm.KeyF4: 4,
	ibmterm.KeyF5: 5, ibmterm.KeyF6: 6, ibmterm.KeyF7: 7, ibmterm.KeyF8: 8, ibmterm.KeyF9: 9,
	ibmterm.KeyF10: 10, ibmterm.KeyF11: 11, ibmterm.KeyF12: 12}

// pfAction is the action of a PF key ("": none).
func pfAction(acts []view.Action, aid ibmterm.Key) string {
	n, ok := pfAIDs[aid]
	if !ok {
		return ""
	}
	for _, a := range acts {
		if a.PF == n {
			return a.ID
		}
	}
	return ""
}

// pfKeys is the key line's part for actions: "PF5=Read new  PF6=Post".
func pfKeys(acts []view.Action, sep string) string {
	var parts []string
	for _, a := range acts {
		if a.PF == 0 {
			continue
		}
		l := a.Short
		if l == "" {
			l = a.Label
		}
		parts = append(parts, fmt.Sprintf("PF%d=%s", a.PF, l))
	}
	return strings.Join(parts, sep)
}

// wrapped is a line's text as rows of a screen width wide.
func wrapped(l view.Line, width int) []string {
	text := l.Text
	indent := ""
	if l.Label != "" {
		indent = strings.Repeat(" ", 14)
		text = fmt.Sprintf("%-13s %s", l.Label, l.Text)
	}
	var out []string
	for {
		r := []rune(text)
		if len(r) <= width {
			return append(out, text)
		}
		cut := width
		if i := strings.LastIndex(string(r[:width]), " "); i > len(indent) {
			cut = len([]rune(string(r[:width])[:i]))
		}
		out = append(out, string(r[:cut]))
		text = indent + strings.TrimLeft(string(r[cut:]), " ")
	}
}

// viewLine is a view's line at row as fields, and the rows it took.
func (u *ui) viewLine(row int, l view.Line) (ibmterm.Screen, int) {
	if l.Bar >= 0 {
		width := u.cols - 32
		return ibmterm.Screen{
			u.text(row, 2, fmt.Sprintf("%s %5s", bbs.Fit(l.Label, 20), l.Text), ibmterm.Green, false),
			u.text(row, 29, u.bar(int(l.Bar*1000+0.5), 1000, width), ibmterm.Turquoise, false),
		}, 1
	}
	var out ibmterm.Screen
	rows := wrapped(l, u.cols-4)
	for i, t := range rows {
		out = append(out, u.text(row+i, 2, t, toneColors[l.Tone], l.Tone == view.Bright))
	}
	return out, len(rows)
}

// PageSize is a table's rows on one screen (perPage).
func (u *ui) PageSize() int { return u.perPage() }

// Narrow is false: a 3270 is 80 columns or more.
func (u *ui) Narrow() bool { return false }

// Say keeps msg for the next screen's message line, after whatever was said
// before it; red if any of it is Bad.
func (u *ui) Say(tn view.Tone, msg string) {
	if tn == view.Bad {
		u.sayBad = true
	}
	if u.say != "" {
		u.say += "  "
	}
	u.say += msg
}

// Menu shows the intro (dropped if the menu has no room for it), then the items
// boxed, or the sysop's display file for the menu if there is one for a 3270,
// and an option line; the item's key typed, or view.Back for PF3.
func (u *ui) Menu(m *view.Menu) (string, error) {
	msg := ""
	for {
		scr := u.frame(screens.Unmark(m.Title), "Enter=Select  PF3=Back", msg)
		msg = ""
		row := 2
		for _, l := range m.Intro {
			if row >= u.rows-5-len(m.Items)-2 {
				break
			}
			fs, n := u.viewLine(row, l)
			scr = append(scr, fs...)
			row += n
		}
		if len(m.Intro) > 0 {
			row++
		}
		var pages [][]string
		var sc *screens.Screen
		shown := false
		if m.Screen != "" {
			pages, sc, shown = u.screenPages(m.Screen, u.rows-4-row)
		}
		if shown && len(pages) > 0 {
			for j, l := range pages[0] {
				scr = append(scr, u.lineFields(sc, row+j, l)...)
			}
		} else {
			if row+len(m.Items)+2 > u.rows-4 {
				row = 2
				scr = scr[:3] // no room for the intro
			}
			right, helps := 44, false
			for _, it := range m.Items {
				helps = helps || it.Help != ""
			}
			if helps && u.cols >= 80 {
				right = u.cols - 3 // what each does beside it
			}
			scr = append(scr, u.boxed(row, 2, row+len(m.Items)+1, right, ibmterm.Blue)...)
			// the labels after the widest key (a word in a Line menu)
			labelAt := 7
			for _, it := range m.Items {
				labelAt = max(labelAt, 4+len(it.Key)+2)
			}
			for i, it := range m.Items {
				scr = append(scr, u.text(row+1+i, 4, it.Key, ibmterm.Yellow, true))
				end := 44
				if right > 44 {
					end = 31
				}
				scr = append(scr, u.spanFields(row+1+i, labelAt, end, it.Label, ibmterm.Green)...) // its tags' colors
				if right > 44 && it.Help != "" {
					scr = append(scr, u.text(row+1+i, 32, bbs.Trunc(it.Help, right-33), ibmterm.Turquoise, false))
				}
			}
		}
		prompt := "Option ===>"
		if m.Prompt != "" {
			prompt = bbs.Trunc(screens.Unmark(m.Prompt), 20) // filled in already, tags marked for a text terminal
		}
		scr = append(scr, u.text(u.rows-3, 2, prompt, ibmterm.Turquoise, false))
		width := 2
		if m.Line {
			width = 12 // a word
		}
		scr = append(scr, u.input(u.rows-3, 4+len([]rune(prompt)), width, "opt", false)...)
		resp, v, err := u.show(scr, nil)
		if err != nil {
			return "", err
		}
		switch resp.Key {
		case ibmterm.KeyF3:
			return view.Back, nil
		case ibmterm.KeyEnter:
		default:
			continue
		}
		key := strings.TrimSpace(v["opt"])
		if key == "" {
			continue
		}
		if k, ok := m.Has(key); ok {
			return k, nil
		}
		msg = "No such option."
	}
}

// Table shows the rows a page at a time, PF7 and PF8 paging (and past the ends
// Less and More, where the table has them): a row picked by anything typed in
// its select field, an action by its PF key, a command from the command line
// where the table has one. Enter with nothing to pick or do is Back. The
// note's first line goes above the column titles, any more (three at most)
// below it, the rows moved down for them.
func (u *ui) Table(t *view.Table) (view.Choice, error) {
	per := u.perPage()
	if t.Command != "" {
		per -= 2
	}
	extra := min(max(len(t.Note)-1, 0), 3, max(per-1, 0)) // note lines past the first
	per -= extra
	pick := t.Pick != ""
	keyLine := func(sel, sep string) string {
		keys := []string{}
		if pick {
			keys = append(keys, sel)
		}
		if k := pfKeys(t.Actions, sep); k != "" {
			keys = append(keys, k)
		}
		return strings.Join(append(keys, "PF3=Back", "PF7/8=Page"), sep)
	}
	keys := keyLine("S+Enter=Select", "  ")
	if len(keys) > u.cols-1 {
		keys = keyLine("S=Select", " ") // many actions: closer
	}
	numW := 0
	mark := false
	for _, r := range t.Rows {
		numW = max(numW, len(r.Num))
		mark = mark || r.Mark
	}
	lead := 2
	if mark {
		lead++
	}
	if numW > 0 {
		lead += numW + 1
	}
	idx, widths := view.Layout(t.Columns, false, u.cols-2-lead)
	top := 0
	msg := ""
	for {
		scr := u.frame(t.Title, keys, msg)
		msg = ""
		if t.Command != "" {
			// the command line first: the cursor goes to it, where an
			// emulator types IND$FILE
			scr = append(scr, u.text(u.rows-3, 0, "Command ===>", ibmterm.Turquoise, false))
			scr = append(scr, u.input(u.rows-3, 13, u.cols-15, "cmd", false)...)
			scr = append(scr, u.text(u.rows-4, 0, t.Command, ibmterm.Blue, false))
		}
		for i := 0; i < len(t.Note) && i <= extra; i++ {
			scr = append(scr, u.text(1+i, 2, t.Note[i].Text, toneColors[t.Note[i].Tone], false))
		}
		if len(t.Columns) > 0 {
			scr = append(scr, u.text(2+extra, 0, strings.Repeat(" ", lead)+view.Cells(t.Columns, idx, widths, view.Titles(t.Columns)),
				ibmterm.Turquoise, false))
		}
		for i := 0; i < per && top+i < len(t.Rows); i++ {
			r := t.Rows[top+i]
			if pick {
				scr = append(scr, ibmterm.Field{Row: 3 + extra + i, Col: 0, Write: true, Name: "s" + strconv.Itoa(i),
					Color: ibmterm.Green, Highlighting: ibmterm.Underscore})
			}
			line := ""
			if mark {
				line = map[bool]string{true: "*", false: " "}[r.Mark]
			}
			if numW > 0 {
				line += fmt.Sprintf("%*s ", numW, r.Num)
			}
			color := ibmterm.Green
			if r.Hot {
				color = ibmterm.White
			}
			scr = append(scr, u.text(3+extra+i, 2, line+view.Cells(t.Columns, idx, widths, r.Cells), color, r.Hot))
		}
		if len(t.Rows) == 0 {
			empty := t.Empty
			if empty == "" {
				empty = "Nothing here yet."
			}
			scr = append(scr, u.text(4+extra, 2, empty, ibmterm.White, false))
		}
		resp, v, err := u.show(scr, nil)
		if err != nil {
			return view.Choice{}, err
		}
		switch resp.Key {
		case ibmterm.KeyF3:
			return view.Choice{Action: view.Back}, nil
		case ibmterm.KeyF7:
			switch {
			case top > 0:
				top = max(0, top-per)
			case t.Less:
				return view.Choice{Action: view.Less}, nil
			default:
				msg = "That is the top."
			}
			continue
		case ibmterm.KeyF8:
			switch {
			case top+per < len(t.Rows):
				top += per
			case t.More:
				return view.Choice{Action: view.More}, nil
			default:
				msg = "That is the end."
			}
			continue
		case ibmterm.KeyEnter:
			if pick {
				for i := 0; i < per && top+i < len(t.Rows); i++ {
					if strings.TrimSpace(v["s"+strconv.Itoa(i)]) != "" {
						return view.Choice{Action: view.Pick, Row: top + i, Num: t.Rows[top+i].Num}, nil
					}
				}
			}
			if cmd := strings.TrimSpace(v["cmd"]); cmd != "" {
				return view.Choice{Action: view.Cmd, Text: cmd}, nil
			}
			if !pick && len(t.Actions) == 0 {
				return view.Choice{Action: view.Back}, nil
			}
			continue
		}
		if id := pfAction(t.Actions, resp.Key); id != "" {
			return view.Choice{Action: id}, nil
		}
	}
}

// Message shows the message, its picture above the body, PF7 and PF8 scrolling;
// PF3 is Back, Enter the message's Default (Back without one), and an action's
// PF key its action.
func (u *ui) Message(m *view.Message) (string, error) {
	off := 0
	msg := ""
	keys := "PF3=Back PF7/8=Scroll"
	if k := pfKeys(m.Actions, " "); k != "" {
		keys += " " + k
	}
	for {
		scr, total := u.messageScreen(m, keys, msg, off)
		msg = ""
		resp, _, err := u.show(scr, nil)
		if err != nil {
			return "", err
		}
		if o, ok := u.scroll(resp.Key, off, total); ok {
			off = o
			continue
		}
		switch resp.Key {
		case ibmterm.KeyF3:
			return view.Back, nil
		case ibmterm.KeyEnter:
			if m.Default != "" {
				return m.Default, nil
			}
			return view.Back, nil
		}
		if id := pfAction(m.Actions, resp.Key); id != "" {
			return id, nil
		}
	}
}

// messageScreen: a message's headers and a window of its body from off
func (u *ui) messageScreen(m *view.Message, keys, msg string, off int) (ibmterm.Screen, int) {
	scr := u.frame(m.Where, keys, msg)
	scr = append(scr,
		u.text(1, 0, "From:", ibmterm.Turquoise, false),
		u.text(1, 6, bbs.Fit(m.From, 24), ibmterm.Yellow, true),
		u.text(1, 32, "To:", ibmterm.Turquoise, false),
		u.text(1, 36, bbs.Fit(m.To, 24), ibmterm.Green, false),
		u.text(2, 0, "Subj:", ibmterm.Turquoise, false),
		u.text(2, 6, m.Subject, ibmterm.White, true),
		u.text(3, 0, "Date:", ibmterm.Turquoise, false),
		u.text(3, 6, m.Date.Format("2006-01-02 15:04"), ibmterm.Green, false),
		u.text(4, 0, u.rule(u.cols-2), ibmterm.Blue, false))
	// the body as written: lines of up to 79, the width of the text editor
	width := min(u.cols-1, bbs.MaxLineLen)
	lines := bbs.Wrap(m.Body, width)
	room := u.rows - 7
	if m.Picture != nil {
		// the picture, then what it is, above the body: the picture's
		// rows are lines of their own, empty (text would clear it)
		rows := m.Picture.Rows
		if rows <= 0 {
			rows = 12
		}
		pic, used := u.picture(m.Picture, 5, 1, min(rows, max(room-5, 4)), u.cols-2)
		if off == 0 {
			scr = append(scr, pic...)
		} else {
			u.pictures = nil // scrolled past
		}
		head := make([]string, used)
		for i := range head {
			head[i] = pictureRow
		}
		if m.Picture.Alt != "" {
			head = append(head, "["+m.Picture.Alt+"]")
		}
		lines = append(append(head, ""), lines...)
	}
	for i := 0; i < room && off+i < len(lines); i++ {
		if lines[off+i] == pictureRow {
			continue
		}
		scr = append(scr, u.text(5+i, 0, bbs.Clean(lines[off+i], width), ibmterm.Green, false))
	}
	return scr, len(lines)
}

// pictureRow is a line of a screen that a picture takes.
const pictureRow = "\x00picture"

// field is a field to type in at row, col, width wide: past the end of the
// row it goes on in the rows below.  The row after it.
func (u *ui) field(row, col, width int, name string, hidden bool) ([]ibmterm.Field, int) {
	if col+1+width <= u.cols-1 {
		return u.input(row, col, width, name, hidden), row + 1
	}
	width = min(width, 4*u.cols-col-2)
	end := row*u.cols + col + 1 + width
	return []ibmterm.Field{
		{Row: row, Col: col, Write: true, Name: name, Hidden: hidden,
			Color: ibmterm.Green, Highlighting: ibmterm.Underscore},
		{Row: end / u.cols, Col: end % u.cols, Autoskip: true},
	}, end/u.cols + 1
}

// Form shows the fields by their labels, a long one going on in the rows below,
// as many pages of them as it takes (PF7 and PF8, what was typed kept); the
// values on Enter, trimmed (a secret's leading spaces kept), and false for PF3.
func (u *ui) Form(f *view.Form) (map[string]string, bool, error) {
	submit := f.Submit
	if submit == "" {
		submit = "OK"
	}
	vals := map[string]string{}
	for _, fd := range f.Fields {
		vals[fd.Name] = fd.Value
	}
	start := 0     // the page's first field
	var back []int // the pages before's first fields
	msg := ""
	for {
		var body, inputs ibmterm.Screen
		row := 2
		for _, l := range f.Intro {
			fs, n := u.viewLine(row, l)
			body = append(body, fs...)
			row += n
		}
		if len(f.Intro) > 0 {
			row++
		}
		end := start
		for ; end < len(f.Fields); end++ {
			if row >= u.rows-3 {
				if end > start {
					break
				}
				row = u.rows - 4 // a page has a field at least, over the intro if need be
			}
			fd := f.Fields[end]
			body = append(body, u.text(row, 2, fmt.Sprintf("%-16s ===>", bbs.Trunc(fd.Label, 16)), ibmterm.Turquoise, false))
			fs, next := u.field(row, 24, fd.Width, fd.Name, fd.Secret) // the label ends at 23
			inputs = append(inputs, fs...)
			row = next
		}
		keys := "Enter=" + submit + "  PF3=Back"
		if start > 0 || end < len(f.Fields) {
			keys += "  PF7/8=Page"
		}
		// the fields first: the cursor goes to the first
		scr := append(inputs, u.frame(f.Title, keys, msg)...)
		scr = append(scr, body...)
		msg = ""
		resp, v, err := u.show(scr, vals)
		if err != nil {
			return nil, false, err
		}
		for _, fd := range f.Fields[start:end] {
			vals[fd.Name] = strings.Trim(v[fd.Name], "\x00")
		}
		switch resp.Key {
		case ibmterm.KeyF3:
			return nil, false, nil
		case ibmterm.KeyF7:
			if len(back) == 0 {
				msg = "That is the first page."
				continue
			}
			start, back = back[len(back)-1], back[:len(back)-1]
		case ibmterm.KeyF8:
			if end >= len(f.Fields) {
				msg = "That is the last page."
				continue
			}
			back, start = append(back, start), end
		case ibmterm.KeyEnter:
			out := map[string]string{}
			for _, fd := range f.Fields {
				if fd.Secret {
					out[fd.Name] = strings.TrimRight(vals[fd.Name], " ")
				} else {
					out[fd.Name] = strings.TrimSpace(vals[fd.Name])
				}
			}
			return out, true, nil
		}
	}
}

// Panel shows the picture, then the lines that fit; an action's PF key is its
// action, PF3 Back, and any other key "".
func (u *ui) Panel(p *view.Panel) (string, error) {
	keys := "PF3=Back"
	if k := pfKeys(p.Actions, "  "); k != "" {
		keys = k + "  " + keys
	}
	scr := u.frame(p.Title, keys, "")
	row := 2
	lines := p.Lines
	if p.Picture != nil {
		rows := p.Picture.Rows
		if rows <= 0 {
			rows = u.rows - len(p.Lines) - 6
		}
		pic, used := u.picture(p.Picture, row, 1, min(max(rows, 4), u.rows-6), u.cols-2)
		scr = append(scr, pic...)
		row += used
		if p.Picture.Alt != "" {
			lines = append([]view.Line{view.T(view.Dim, "["+p.Picture.Alt+"]")}, lines...)
		}
	}
	for _, l := range lines {
		if row >= u.rows-3 {
			break
		}
		fs, n := u.viewLine(row, l)
		scr = append(scr, fs...)
		row += n
	}
	resp, _, err := u.show(scr, nil)
	if err != nil {
		return "", err
	}
	if resp.Key == ibmterm.KeyF3 {
		return view.Back, nil
	}
	return pfAction(p.Actions, resp.Key), nil
}

// Edit is the editor for the draft, its quote for the body when it has none;
// PF5 sends it through CheckTo and Send (the To kept as it was if NoTo), their
// errors shown to put right.
func (u *ui) Edit(d *view.Draft) (bool, error) {
	body := d.Body
	if len(body) == 0 {
		body = d.Quote
	}
	return u.editor(d.Title, d.To, d.Subject, body, func(to, subject string, body []string) error {
		if d.NoTo {
			to = d.To
		}
		if strings.TrimSpace(to) == "" {
			return fmt.Errorf("say who it is to")
		}
		if d.CheckTo != nil {
			if err := d.CheckTo(strings.TrimSpace(to)); err != nil {
				return err
			}
		}
		return d.Send(strings.TrimSpace(to), subject, body)
	})
}

// Confirm asks a question answered Y or N: Enter with nothing typed is def, PF3
// no.
func (u *ui) Confirm(question string, def bool) (bool, error) {
	yn := "N"
	if def {
		yn = "Y"
	}
	// a long question wrapped, the answer after its last line (or below it)
	lines := bbs.Wrap(question+" (Y/N)", u.cols-6)
	if len(lines) > u.rows-8 {
		lines = lines[:u.rows-8]
	}
	last := lines[len(lines)-1]
	row, col := 4+len(lines)-1, 2+len([]rune(last))+2
	if col+3 > u.cols {
		row, col = row+1, 2
	}
	msg := ""
	for {
		scr := ibmterm.Screen{}
		scr = append(scr, u.input(row, col, 1, "yn", false)...)
		scr = append(scr, u.frame("", "Enter=Answer  PF3=No", msg)...)
		for i, l := range lines {
			scr = append(scr, u.text(4+i, 2, l, ibmterm.White, true))
		}
		resp, v, err := u.show(scr, map[string]string{"yn": yn})
		if err != nil {
			return false, err
		}
		if resp.Key == ibmterm.KeyF3 {
			return false, nil
		}
		if resp.Key != ibmterm.KeyEnter {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(v["yn"])) {
		case "Y":
			return true, nil
		case "N":
			return false, nil
		case "":
			return def, nil
		}
		msg = "Y or N."
	}
}

// Show shows the lines, wrapped, and their bars, a page at a time until PF3 or
// Enter.
func (u *ui) Show(title string, lines []view.Line) error {
	var out []string
	var colors []ibmterm.Color
	for _, l := range lines {
		if l.Bar >= 0 {
			out = append(out, fmt.Sprintf("  %s %5s %s", bbs.Fit(l.Label, 20), l.Text,
				u.bar(int(l.Bar*1000+0.5), 1000, u.cols-32)))
			colors = append(colors, ibmterm.Turquoise)
			continue
		}
		for _, w := range wrapped(l, u.cols-2) {
			out = append(out, w)
			colors = append(colors, toneColors[l.Tone])
		}
	}
	return u.listColored(title, "", out, colors)
}
