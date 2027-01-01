package bot

import (
	"context"
	"strings"
	"testing"
)

func TestActionesCommandCoverage(t *testing.T) {
	mainOnly := []string{HierarchyCommand, ListCommand, CalendarCommand, AgendaCommand, NextCommand, ScriptureCommand, VerbumCommand, LiturgyCommand, WarnCommand, RevokeCommand}
	common := []string{HelpCommand, ProvocationCommand, CurCommand, CurSolutionCommand, AnagramCommand, CalculusCommand, CalculusSolutionCommand, AenigmaCommand,AenigmaSolutionCommand,FabulaCommand, DuellumCommand, SolutionCommand, ResolutionCommand, ProvocationStatusCommand, ProfileCommand, RankingCommand, HonorsCommand, VictorCommand, PodiumCommand, PortraitCommand}
	hidden := []string{AppointCommand, RemoveRoleCommand, FormalizeRoleCommand, RenewRoleCommand, NoticeCommand, ScheduleCommand, NoticeListCommand, CancelCommand, RescheduleCommand, IdentityCommand, PrivateHelpCommand, "!$siste", "!$resume", "!$status"}

	seen := map[string]bool{}
	for _, entry := range groupCommands {
		if seen[entry.name] || entry.name == "" {
			t.Fatalf("duplicate or empty command: %q", entry.name)
		}
		seen[entry.name] = true
		if entry.section != monarchCommands && entry.description == "" {
			t.Errorf("missing public help description for %s", entry.name)
		}
	}

	for _, tc := range []struct {
		name           string
		cert, redirect bool
	}{
		{"main", false, false},
		{"main with dedicated Certamen", false, true},
		{"Certamen", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, admin := range []bool{false, true} {
				p := Participant{IDs: []string{"member@lid"}, Primary: "member@lid", Admin: admin}
				api := &groupFake{ps: []Participant{p}}
				h := Handler{API: api, Group: "g@g.us", Name: "Praeco", MaxWarnings: 3, CertamenOnly: tc.cert, RedirectChallenges: tc.redirect}
				h.Handle(context.Background(), Message{Group: h.Group, ID: "help", SenderIDs: p.IDs, Text: HelpCommand})
				if len(api.replies) != 1 {
					t.Fatalf("expected one help message, got %d", len(api.replies))
				}
				help := api.replies[0]
				for _, cmd := range common {
					if !Known(cmd) || !certamenCommand(cmd) || !strings.Contains(help, "*"+cmd+"*") {
						t.Errorf("missing shared command %s", cmd)
					}
				}
				for _, cmd := range mainOnly {
					if !Known(cmd) || certamenCommand(cmd) || strings.Contains(help, "*"+cmd+"*") == tc.cert {
						t.Errorf("wrong group visibility for %s", cmd)
					}
				}
				for _, cmd := range hidden {
					if strings.Contains(help, cmd) {
						t.Errorf("hidden command advertised: %s", cmd)
					}
				}
				for _, entry := range groupCommands {
					want := entry.section != monarchCommands && (!tc.cert || certamenCommand(entry.name))
					if strings.Contains(help, "*"+entry.name+"*") != want {
						t.Errorf("inventory disagrees with help for %s", entry.name)
					}
				}
				if tc.redirect && !strings.Contains(help, "exclusivamente no grupo Certamen") {
					t.Error("missing redirect instructions")
				}
			}
		})
	}
}
