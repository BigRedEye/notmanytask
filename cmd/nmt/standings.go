package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"

	"github.com/spf13/cobra"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/bigredeye/notmanytask/internal/deadlines"
	"github.com/bigredeye/notmanytask/internal/scorer"
)

func makeDumpStandingsCommand() *cobra.Command {
	var group string
	cmd := &cobra.Command{
		Use:   "standings",
		Short: "Dump standings as TSV",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			nmt, err := newClient()
			if err != nil {
				return err
			}
			standings, err := nmt.LoadStandings(group)
			if err != nil {
				return err
			}
			return writeStandings(cmd.OutOrStdout(), standings)
		},
	}
	cmd.Flags().StringVar(&group, "group", "hse", "Group name")
	return cmd
}

func writeTSV(out io.Writer, rows [][]string) error {
	w := csv.NewWriter(out)
	w.Comma = '\t'
	return w.WriteAll(rows)
}

func writeStandings(out io.Writer, standings *scorer.Standings) error {
	if standings.Deadlines == nil {
		return fmt.Errorf("standings missing task definitions")
	}
	// Keep the legacy alphabetical dump. For courses with marks, use
	// the same order as the public standings.
	if standings.Deadlines.Scoring.MaxMark == 0 {
		sort.Slice(standings.Users, func(i, j int) bool {
			return username(&standings.Users[i].User) < username(&standings.Users[j].User)
		})
	}

	header := []string{"login", "name", "mark"}
	var tasks []deadlines.Task
	var statusColumns []string
	for _, group := range standings.Deadlines.Assignments {
		for _, task := range group.Tasks {
			tasks = append(tasks, task)
			header = append(header, task.Task)
			if task.Kind == deadlines.TaskKindManual {
				statusColumns = append(statusColumns, task.Task+":status")
			}
		}
	}
	rows := [][]string{append(header, statusColumns...)}
	p := message.NewPrinter(language.Russian)
	for _, user := range standings.Users {
		row := []string{user.User.GitlabLogin, username(&user.User), p.Sprintf("%g", user.FinalMark)}
		var statuses []string
		i := 0
		for _, group := range user.Groups {
			for _, task := range group.Tasks {
				if i >= len(tasks) || task.Task != tasks[i].Task {
					return fmt.Errorf("unexpected task %q for %s", task.Task, user.User.GitlabLogin)
				}
				score := fmt.Sprintf("%g", task.Score)
				if task.Status == scorer.TaskStatusPending || (task.Status == scorer.TaskStatusAuto && user.GradePending()) {
					score = task.Status
				}
				row = append(row, score)
				if tasks[i].Kind == deadlines.TaskKindManual {
					statuses = append(statuses, task.Status)
				}
				i++
			}
		}
		if i != len(tasks) {
			return fmt.Errorf("incomplete task list for %s", user.User.GitlabLogin)
		}
		rows = append(rows, append(row, statuses...))
	}
	return writeTSV(out, rows)
}

func username(user *scorer.User) string {
	first, last := user.FirstName, user.LastName
	if user.GitlabLogin == "denisrtyhb" {
		last, first = first, last
	}
	return fmt.Sprintf("%s %s", last, first)
}
