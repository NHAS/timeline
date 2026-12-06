package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func loadTemplates() {
	for _, name := range pageList {
		pages[name] = template.Must(template.New("base.html").
			ParseFS(assets, "templates/base.html", "templates/"+name+".html"))
	}
}

func (a *App) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := pages[name].ExecuteTemplate(&buf, "base.html", data); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (a *App) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "something went wrong", http.StatusInternalServerError)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// ---------- time handling ----------

// parseTime turns a stored time string into a sortable number.
func parseTime(s string) (int64, error) {

	parts := strings.SplitN(s, "-", 2)
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid time, no starting age: %q", s)
	}

	if _, err := strconv.ParseInt(parts[0], 10, 64); err != nil {
		return 0, fmt.Errorf("invalid time, starting age could not be parsed as number: %w", err)
	}

	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, parts[1]); err == nil {

			time := t.Unix()
			if time < 0 {
				// we cant handle negative numbers in our time, so invert, then invert the invert if unix is negative at the end
				time = -time
			}

			n, err := strconv.ParseInt(fmt.Sprintf("%s%d", parts[0], time), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("failed to parse time as int: %w", err)
			}

			if t.Unix() < 0 {
				n = -n
			}

			return n, nil
		}
	}
	return 0, fmt.Errorf("%q is not a valid date", s)
}

func formatTime(s string) string {

	parts := strings.SplitN(s, "-", 2)
	if len(parts) != 2 {
		return ""
	}

	if t, err := time.Parse("2006-01-02 15:04", parts[1]); err == nil {
		return "Age " + parts[0] + ", " + t.Format("2 Jan 2006, 15:04")
	}
	if t, err := time.Parse("2006-01-02", parts[1]); err == nil {
		return "Age " + parts[0] + ", " + t.Format("2 Jan 2006")
	}
	return s
}

func decorate(e *Event, tm map[int64]Characters) {
	if e.CharacterID.Valid {
		if t, ok := tm[e.CharacterID.Int64]; ok {
			e.CharacterName, e.Color = t.Name, t.Color
		}
	}
	if e.Color == "" {
		e.Color = neutralColor
	}
	e.Start = formatTime(e.StartsAt)
	e.When = e.Start
	if e.EndsAt != "" {
		e.When += " → " + formatTime(e.EndsAt)
	}
	e.key, _ = parseTime(e.StartsAt)
}

func storyHref(id int64, view, filter string) string {
	q := url.Values{}
	if view == "lanes" {
		q.Set("view", "lanes")
	}
	if filter != "" {
		q.Set("character", filter)
	}
	href := fmt.Sprintf("/stories/%d", id)
	if len(q) > 0 {
		href += "?" + q.Encode()
	}
	return href
}

func buildLanes(characters []Characters, evs []Event, filter string) ([]LaneCol, []LaneRow) {
	var cols []LaneCol
	idx := map[int64]int{}
	for _, t := range characters {
		if filter == "" || filter == strconv.FormatInt(t.ID, 10) {
			idx[t.ID] = len(cols)
			cols = append(cols, LaneCol{Name: t.Name, Color: t.Color})
		}
	}
	unassigned := -1
	for _, e := range evs {
		if !e.CharacterID.Valid {
			unassigned = len(cols)
			cols = append(cols, LaneCol{Name: "Unassigned", Color: neutralColor})
			break
		}
	}
	var rows []LaneRow
	var last int64
	for i, e := range evs {
		if i == 0 || e.key != last {
			rows = append(rows, LaneRow{When: e.Start, Cells: make([][]Event, len(cols))})
			last = e.key
		}
		c := unassigned
		if e.CharacterID.Valid {
			c = idx[e.CharacterID.Int64]
		}
		row := &rows[len(rows)-1]
		row.Cells[c] = append(row.Cells[c], e)
	}
	return cols, rows
}

func cleanColor(c string, fallback string) string {
	c = strings.TrimSpace(c)
	if colorRe.MatchString(c) {
		return strings.ToLower(c)
	}
	return fallback
}
