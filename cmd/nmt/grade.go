package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bigredeye/notmanytask/api"
)

func parseGradeScore(s string) (api.GradeScore, error) {
	return api.ParseGradeScore(strings.ReplaceAll(s, ",", "."))
}

func makeGradeCommand() *cobra.Command {
	var req api.GradesRequest
	var task, login, score string
	var pending bool

	cmd := &cobra.Command{Use: "grade", Short: "Manage manual task grades"}
	cmd.PersistentFlags().StringVar(&req.Group, "group", "hse", "Course group")
	cmd.PersistentFlags().StringVar(&task, "task", "", "Task name (omit for a CSV with a task column)")
	cmd.PersistentFlags().BoolVar(&req.DryRun, "dry-run", false, "Validate and preview changes without writing")

	single := func(c *cobra.Command, args []string) error {
		if login == "" || task == "" {
			return fmt.Errorf("--user and --task are required")
		}
		g := api.Grade{Login: login, Task: task}
		switch {
		case c.Name() == "reset":
			g.Action = api.GradeReset
		case pending:
			g.Action = api.GradePending
		case c.Flags().Changed("score"):
			points, err := parseGradeScore(score)
			if err != nil {
				return fmt.Errorf("--score: %w", err)
			}
			g.Score = &points
		default:
			return fmt.Errorf("provide --score or --pending")
		}
		req.Grades = []api.Grade{g}
		return applyGrades(c, req)
	}

	set := &cobra.Command{Use: "set", Short: "Record a score or mark attendance", Args: cobra.NoArgs, RunE: single}
	set.Flags().StringVar(&score, "score", "", "Score with up to two decimal places, including zero")
	set.Flags().BoolVar(&pending, "pending", false, "Mark attendance pending a score, disabling automatic credit")
	set.MarkFlagsMutuallyExclusive("score", "pending")
	reset := &cobra.Command{Use: "reset", Short: "Restore the task default", Args: cobra.NoArgs, RunE: single}
	for _, sub := range []*cobra.Command{set, reset} {
		sub.Flags().StringVar(&login, "user", "", "Student GitLab login")
	}

	load := &cobra.Command{
		Use:   "import FILE",
		Short: "Import login,task,score CSV or login,score with --task (use - for stdin)",
		Long: "Apply one CSV file atomically. Use login,task,score or login,score with --task.\n" +
			"Use a score with up to two decimal places, pending or reset. Use - for stdin.",
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			in := c.InOrStdin()
			if args[0] != "-" {
				f, err := os.Open(args[0])
				if err != nil {
					return err
				}
				defer f.Close()
				in = f
			}
			grades, err := readGrades(in, task)
			if err != nil {
				return err
			}
			req.Grades = grades
			return applyGrades(c, req)
		},
	}
	cmd.AddCommand(set, reset, load)
	return cmd
}

func applyGrades(cmd *cobra.Command, req api.GradesRequest) error {
	client, err := newClient()
	if err != nil {
		return err
	}
	changes, err := client.ApplyGrades(req)
	if err != nil {
		return err
	}
	if req.DryRun {
		cmd.PrintErrln("Dry run, no grades written")
	}
	rows := [][]string{{"login", "task", "before", "after"}}
	for _, c := range changes {
		rows = append(rows, []string{c.Login, c.Task, c.Before, c.After})
	}
	return writeTSV(cmd.OutOrStdout(), rows)
}

func readGrades(in io.Reader, task string) ([]api.Grade, error) {
	want := []string{"login", "task", "score"}
	if task != "" {
		want = []string{"login", "score"}
	}
	r := csv.NewReader(in)
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("reading CSV header: %w", err)
	}
	header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	if !slices.Equal(header, want) {
		return nil, fmt.Errorf("expected CSV header %s", strings.Join(want, ","))
	}

	var grades []api.Grade
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		line, _ := r.FieldPos(0)
		g := api.Grade{Login: strings.TrimSpace(row[0]), Task: task}
		if task == "" {
			g.Task = strings.TrimSpace(row[1])
		}
		if g.Login == "" || g.Task == "" {
			return nil, fmt.Errorf("CSV line %d: missing login or task", line)
		}
		value := strings.TrimSpace(row[len(row)-1])
		switch value {
		case api.GradePending, api.GradeReset:
			g.Action = value
		default:
			score, err := parseGradeScore(value)
			if err != nil {
				return nil, fmt.Errorf("CSV line %d: expected a score with up to two decimal places, pending or reset, got %q", line, value)
			}
			g.Score = &score
		}
		grades = append(grades, g)
	}
	if len(grades) == 0 {
		return nil, fmt.Errorf("CSV contains no grades")
	}
	return grades, nil
}
