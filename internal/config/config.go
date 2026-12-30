package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Name, GroupJID, CertamenJID, AdminGroupJID, DataDir                                         string
	MonitorRepo, MonitorBranch, MonitorPath, MonitorToken                        string
	AdminRepo, AdminBranch, AdminToken                                           string
	NoticesPath, CalendarPath, GovernancePath, ProvocationsPath, CuriositiesPath, DuelsPath string
	PublicToken, PublicHierarchyPath, PublicHistoryPath                          string
	PollInterval                                                                 time.Duration
	CertamenTimes                                                                []string
	MaxWarnings                                                                  int
	UserCooldown, FailurePause                                                   time.Duration
	FailureThreshold, MentionDailyLimit                                          int
	Typing                                                                       bool
	TypingMin                                                                    time.Duration
	Location                                                                     *time.Location
	AnnounceExisting, AnnounceEdits                                              bool
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return fallback
}

func boolEnv(key string, fallback bool) (bool, error) {
	v := env(key, strconv.FormatBool(fallback))
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func Load(run bool) (Config, error) {
	c := Config{
		Name:                env("PRAECO_NAME", "Praeco"),
		GroupJID:            env("PRAECO_GROUP_JID", ""),
		CertamenJID:         env("PRAECO_CERTAMEN_JID", ""),
		AdminGroupJID:       env("PRAECO_ADMIN_GROUP_JID", ""),
		DataDir:             env("PRAECO_DATA_DIR", "./data"),
		MonitorRepo:         env("PRAECO_MONITOR_REPO", ""),
		MonitorBranch:       env("PRAECO_MONITOR_BRANCH", "main"),
		MonitorPath:         env("PRAECO_MONITOR_PATH", "ATUALIZACOES.md"),
		MonitorToken:        env("PRAECO_MONITOR_TOKEN", ""),
		AdminRepo:           env("PRAECO_ADMIN_REPO", ""),
		AdminBranch:         env("PRAECO_ADMIN_BRANCH", "main"),
		AdminToken:          env("PRAECO_ADMIN_TOKEN", ""),
		NoticesPath:         env("PRAECO_NOTICES_PATH", "AVISOS.md"),
		CalendarPath:        env("PRAECO_CALENDAR_PATH", "CALENDARIO.md"),
		GovernancePath:      env("PRAECO_GOVERNANCE_PATH", "GOVERNANCA.json"),
		ProvocationsPath:    env("PRAECO_PROVOCATIONS_PATH", "PROVOCATIONES.json"),
		CuriositiesPath:     env("PRAECO_CURIOSITIES_PATH", "CURIOSITATES.json"),
		DuelsPath:           env("PRAECO_DUELS_PATH", "DUELLA.json"),
		PublicToken:         env("PRAECO_PUBLIC_TOKEN", ""),
		PublicHierarchyPath: env("PRAECO_PUBLIC_HIERARCHY_PATH", "HIERARQUIA.md"),
		PublicHistoryPath:   env("PRAECO_PUBLIC_HISTORY_PATH", "HISTORICO_NOMEACOES.md"),
	}
	if c.DataDir == "" {
		return c, errors.New("PRAECO_DATA_DIR must not be empty")
	}
	if !run {
		return c, nil
	}
	if c.Name == "" || len([]rune(c.Name)) > 80 || strings.ContainsAny(c.Name, "\r\n") {
		return c, errors.New("PRAECO_NAME must be a single line of at most 80 characters")
	}
	if !repoName.MatchString(c.MonitorRepo) || !repoName.MatchString(c.AdminRepo) {
		return c, errors.New("PRAECO_MONITOR_REPO and PRAECO_ADMIN_REPO must be owner/repository")
	}
	if strings.EqualFold(c.MonitorRepo, c.AdminRepo) {
		return c, errors.New("The administrative repository must be separate from the monitored repository")
	}
	if c.AdminToken == "" {
		return c, errors.New("PRAECO_ADMIN_TOKEN is required")
	}
	if !strings.HasSuffix(c.GroupJID, "@g.us") {
		return c, errors.New("PRAECO_GROUP_JID must be a WhatsApp group JID; use 'praeco groups'")
	}
	if c.CertamenJID != "" && (!strings.HasSuffix(c.CertamenJID, "@g.us") || c.CertamenJID == c.GroupJID) {
		return c, errors.New("PRAECO_CERTAMEN_JID must be a different WhatsApp group JID")
	}
	if c.AdminGroupJID != "" && (!strings.HasSuffix(c.AdminGroupJID, "@g.us") || c.AdminGroupJID == c.GroupJID || c.AdminGroupJID == c.CertamenJID) {
		return c, errors.New("PRAECO_ADMIN_GROUP_JID must be a separate WhatsApp group JID")
	}
	if raw := env("PRAECO_CERTAMEN_TIMES", ""); raw != "" {
		if c.CertamenJID == "" {
			return c, errors.New("scheduled challenges require PRAECO_CERTAMEN_JID")
		}
		seen := map[string]bool{}
		for _, value := range strings.Split(raw, ",") {
			value = strings.TrimSpace(value)
			t, e := time.Parse("15:04", value)
			if e != nil || t.Format("15:04") != value || seen[value] {
				return c, errors.New("PRAECO_CERTAMEN_TIMES must contain distinct HH:MM times separated by commas")
			}
			seen[value] = true
			c.CertamenTimes = append(c.CertamenTimes, value)
		}
	}
	for _, v := range []string{c.MonitorPath, c.MonitorBranch, c.AdminBranch, c.NoticesPath, c.CalendarPath, c.GovernancePath, c.ProvocationsPath, c.CuriositiesPath, c.DuelsPath, c.PublicHierarchyPath, c.PublicHistoryPath} {
		if v == "" || strings.ContainsAny(v, "\r\n") || strings.HasPrefix(v, "/") {
			return c, errors.New("invalid repository path or branch")
		}
		for _, p := range strings.Split(v, "/") {
			if p == "" || p == "." || p == ".." {
				return c, errors.New("invalid repository path or branch")
			}
		}
	}
	if c.DuelsPath == c.CuriositiesPath || c.DuelsPath == c.ProvocationsPath || c.DuelsPath == c.GovernancePath || c.DuelsPath == c.NoticesPath || c.DuelsPath == "ADVERTENCIAS.json" || c.DuelsPath == "ADVERTENCIAS.md" {
		return c, errors.New("duel bank path must be distinct")
	}
	if c.CuriositiesPath == c.ProvocationsPath || c.CuriositiesPath == c.GovernancePath || c.CuriositiesPath == c.NoticesPath || c.CuriositiesPath == "ADVERTENCIAS.json" || c.CuriositiesPath == "ADVERTENCIAS.md" || c.ProvocationsPath == c.GovernancePath || c.ProvocationsPath == c.NoticesPath || c.ProvocationsPath == "ADVERTENCIAS.json" || c.ProvocationsPath == "ADVERTENCIAS.md" || c.NoticesPath == c.GovernancePath || c.NoticesPath == "ADVERTENCIAS.json" || c.NoticesPath == "ADVERTENCIAS.md" || c.GovernancePath == "ADVERTENCIAS.json" || c.GovernancePath == "ADVERTENCIAS.md" || c.MonitorPath == c.CalendarPath {
		return c, errors.New("repository paths must be distinct")
	}
	if c.PublicToken != "" {
		if c.PublicHierarchyPath == c.PublicHistoryPath || c.PublicHierarchyPath == c.CalendarPath || c.PublicHistoryPath == c.CalendarPath || c.PublicHierarchyPath == c.MonitorPath || c.PublicHistoryPath == c.MonitorPath || !strings.HasSuffix(c.PublicHierarchyPath, ".md") || !strings.HasSuffix(c.PublicHistoryPath, ".md") {
			return c, errors.New("public governance document paths must be distinct Markdown files")
		}
	}
	var err error
	c.PollInterval, err = time.ParseDuration(env("PRAECO_POLL_INTERVAL", "120s"))
	if err != nil || c.PollInterval < 30*time.Second {
		return c, errors.New("PRAECO_POLL_INTERVAL must be at least 30s")
	}
	c.MaxWarnings, err = strconv.Atoi(env("PRAECO_MAX_WARNINGS", "3"))
	if err != nil || c.MaxWarnings < 1 || c.MaxWarnings > 99 {
		return c, errors.New("PRAECO_MAX_WARNINGS must be between 1 and 99")
	}
	c.Location, err = time.LoadLocation(env("PRAECO_TIMEZONE", "America/Sao_Paulo"))
	if err != nil {
		return c, fmt.Errorf("invalid PRAECO_TIMEZONE: %w", err)
	}
	c.UserCooldown, err = time.ParseDuration(env("PRAECO_USER_COOLDOWN", "4s"))
	if err != nil || c.UserCooldown < 0 || c.UserCooldown > time.Hour {
		return c, errors.New("PRAECO_USER_COOLDOWN must be between 0s and 1h")
	}
	c.FailurePause, err = time.ParseDuration(env("PRAECO_FAILURE_PAUSE", "15m"))
	if err != nil || c.FailurePause < time.Minute {
		return c, errors.New("PRAECO_FAILURE_PAUSE must be at least 1m")
	}
	c.FailureThreshold, err = strconv.Atoi(env("PRAECO_FAILURE_THRESHOLD", "3"))
	if err != nil || c.FailureThreshold < 1 || c.FailureThreshold > 20 {
		return c, errors.New("PRAECO_FAILURE_THRESHOLD must be between 1 and 20")
	}
	c.MentionDailyLimit, err = strconv.Atoi(env("PRAECO_MENTION_DAILY_LIMIT", "3"))
	if err != nil || c.MentionDailyLimit < 1 || c.MentionDailyLimit > 100 {
		return c, errors.New("PRAECO_MENTION_DAILY_LIMIT must be between 1 and 100")
	}
	c.Typing, err = boolEnv("PRAECO_TYPING", true)
	if err != nil {
		return c, err
	}
	c.TypingMin, err = time.ParseDuration(env("PRAECO_TYPING_MIN", "4s"))
	if err != nil || c.TypingMin < 0 || c.TypingMin > 4*time.Second {
		return c, errors.New("PRAECO_TYPING_MIN must be between 0s and 4s")
	}
	c.AnnounceExisting, err = boolEnv("PRAECO_ANNOUNCE_EXISTING", false)
	if err != nil {
		return c, err
	}
	c.AnnounceEdits, err = boolEnv("PRAECO_ANNOUNCE_EDITS", false)
	if err != nil {
		return c, err
	}
	return c, nil
}
