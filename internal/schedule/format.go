package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var validID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)

type Notice struct {
	ID, Title, Body string
	Created, At     time.Time
	All, Cancelled  bool
}
type Activity struct {
	ID, Title, Body, Place string
	Start                  time.Time
	Duration               time.Duration
	Reminders              []time.Duration
	All, Cancelled         bool
}
type section struct {
	title, body string
	fields      map[string]string
}

func sections(raw string) ([]section, error) {
	var list []section
	var cur *section
	var lines []string
	metadata := false
	flush := func() {
		if cur != nil {
			cur.body = strings.TrimSpace(strings.Join(lines, "\n"))
			list = append(list, *cur)
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			cur = &section{title: strings.TrimSpace(line[3:]), fields: map[string]string{}}
			lines = nil
			metadata = true
			continue
		}
		if cur == nil {
			continue
		}
		if metadata {
			if strings.TrimSpace(line) == "" {
				if len(cur.fields) > 0 {
					metadata = false
				}
				continue
			}
			k, v, ok := strings.Cut(strings.TrimPrefix(line, "- "), ":")
			if !strings.HasPrefix(line, "- ") || !ok {
				return nil, errors.New("invalid scheduling metadata; separate body with blank line")
			}
			k = strings.ToLower(strings.TrimSpace(k))
			if _, exists := cur.fields[k]; exists {
				return nil, errors.New("duplicate scheduling field")
			}
			cur.fields[k] = strings.TrimSpace(v)
		} else {
			lines = append(lines, line)
		}
	}
	flush()
	if len(list) > 1000 {
		return nil, errors.New("too many scheduling entries")
	}
	return list, nil
}
func Date(s string, loc *time.Location) (time.Time, error) {
	if t, e := time.Parse(time.RFC3339, s); e == nil {
		return t, nil
	}
	t, e := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if e != nil {
		return time.Time{}, errors.New("use AAAA-MM-DD HH:MM or RFC3339")
	}
	// A nonexistent local time (e.g. DST transition) is rejected.
	if t.Format("2006-01-02 15:04") != s {
		return time.Time{}, errors.New("invalid local time")
	}
	return t, nil
}
func knownFields(s section, allowed ...string) error {
	set := map[string]bool{}
	for _, key := range allowed {
		set[key] = true
	}
	for key := range s.fields {
		if !set[key] {
			return errors.New("unknown scheduling field")
		}
	}
	return nil
}
func flag(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "sim", "yes", "true":
		return true, nil
	case "", "não", "nao", "no", "false":
		return false, nil
	}
	return false, errors.New("invalid mention flag")
}
func status(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "", "ativo":
		return false, nil
	case "cancelado":
		return true, nil
	}
	return false, errors.New("invalid status")
}
func validateText(title, body string) error {
	if title == "" || utf8.RuneCountInString(title) > 160 || strings.ContainsAny(title, "\r\n") || utf8.RuneCountInString(body) > 2000 || strings.Contains("\n"+body, "\n## ") {
		return errors.New("invalid title/body (160/2000 characters; no level-two headings in body)")
	}
	return nil
}
func ParseNotices(raw string, loc *time.Location) ([]Notice, error) {
	ss, e := sections(raw)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	out := make([]Notice, 0, len(ss))
	for _, s := range ss {
		if e = knownFields(s, "id", "criado", "envio", "mencionar todos", "estado"); e != nil {
			return nil, e
		}
		id := s.fields["id"]
		if !validID.MatchString(id) || seen[id] {
			return nil, errors.New("invalid or duplicate notice ID")
		}
		seen[id] = true
		if e = validateText(s.title, s.body); e != nil || s.body == "" {
			return nil, errors.New("invalid notice text")
		}
		created, e := Date(s.fields["criado"], loc)
		if e != nil {
			return nil, e
		}
		at := created
		if !strings.EqualFold(s.fields["envio"], "imediato") {
			at, e = Date(s.fields["envio"], loc)
			if e != nil {
				return nil, e
			}
		}
		all, e := flag(s.fields["mencionar todos"])
		if e != nil {
			return nil, e
		}
		cancelled, e := status(s.fields["estado"])
		if e != nil {
			return nil, e
		}
		out = append(out, Notice{id, s.title, s.body, created, at, all, cancelled})
	}
	return out, nil
}
func NoticesMarkdown(ns []Notice) string {
	var b strings.Builder
	b.WriteString("# Avisos institucionais privados\n\nRegistro de avisos do bot. Preserve os IDs; não exclua avisos enviados. Horários em RFC3339.\n\n")
	for _, n := range ns {
		state := "ativo"
		if n.Cancelled {
			state = "cancelado"
		}
		all := "não"
		if n.All {
			all = "sim"
		}
		fmt.Fprintf(&b, "## %s\n\n- ID: %s\n- Criado: %s\n- Envio: %s\n- Mencionar todos: %s\n- Estado: %s\n\n%s\n\n", n.Title, n.ID, n.Created.Format(time.RFC3339), n.At.Format(time.RFC3339), all, state, n.Body)
	}
	return b.String()
}
func ParseCalendar(raw string, loc *time.Location) ([]Activity, error) {
	ss, e := sections(raw)
	if e != nil {
		return nil, e
	}
	seen := map[string]bool{}
	out := make([]Activity, 0, len(ss))
	for _, s := range ss {
		if e = knownFields(s, "id", "data", "horário", "duração", "local", "lembretes", "mencionar todos", "estado"); e != nil {
			return nil, e
		}
		id := s.fields["id"]
		if !validID.MatchString(id) || seen[id] {
			return nil, errors.New("invalid or duplicate activity ID")
		}
		seen[id] = true
		if e = validateText(s.title, s.body); e != nil {
			return nil, e
		}
		start, e := Date(s.fields["data"]+" "+s.fields["horário"], loc)
		if e != nil {
			return nil, e
		}
		duration := 0
		if raw := s.fields["duração"]; raw != "" {
			duration, e = strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(raw, "minutos")))
			if e != nil || duration < 0 || duration > 1440 {
				return nil, errors.New("invalid activity duration (minutes)")
			}
		}
		var reminders []time.Duration
		offsets := map[time.Duration]bool{}
		if s.fields["lembretes"] != "" {
			for _, raw := range strings.Split(s.fields["lembretes"], ",") {
				raw = strings.TrimSpace(strings.ReplaceAll(raw, "min", "m"))
				d, e := time.ParseDuration(raw)
				if e != nil || d < 0 || d > 30*24*time.Hour || offsets[d] {
					return nil, errors.New("invalid or duplicate reminder")
				}
				offsets[d] = true
				reminders = append(reminders, d)
			}
		}
		if len(reminders) > 10 {
			return nil, errors.New("too many reminders")
		}
		all, e := flag(s.fields["mencionar todos"])
		if e != nil {
			return nil, e
		}
		cancelled, e := status(s.fields["estado"])
		if e != nil {
			return nil, e
		}
		place := s.fields["local"]
		if utf8.RuneCountInString(place) > 300 {
			return nil, errors.New("invalid location")
		}
		out = append(out, Activity{id, s.title, s.body, place, start, time.Duration(duration) * time.Minute, reminders, all, cancelled})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
