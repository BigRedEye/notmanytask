package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/spf13/cobra"
	"go.uber.org/atomic"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/bigredeye/notmanytask/internal/models"
	"github.com/bigredeye/notmanytask/internal/scorer"
	"github.com/bigredeye/notmanytask/pkg/client/notmanytask"
)

var log *zap.Logger

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func unwrap[T any](value T, err error) T {
	check(err)
	return value
}

type runOption func(*exec.Cmd)
type watcherOption func(*exec.Cmd)

func WithDir(dir string) runOption {
	_ = os.MkdirAll(dir, 0755)
	return func(c *exec.Cmd) {
		c.Dir = dir
	}
}

func WithStdin(file string) runOption {
	f, err := os.Open(file)
	if err != nil {
		panic(err)
	}
	return func(c *exec.Cmd) {
		c.Stdin = f
	}
}

func WithStderr(file string) runOption {
	_ = os.MkdirAll(path.Dir(file), 0755)
	w, err := os.Create(file)
	if err != nil {
		panic(err)
	}
	return func(c *exec.Cmd) {
		c.Stderr = w
	}
}

func WithStdout(file string) runOption {
	_ = os.MkdirAll(path.Dir(file), 0755)
	w, err := os.Create(file)
	if err != nil {
		panic(err)
	}
	return func(c *exec.Cmd) {
		c.Stdout = w
	}
}

func Run(fmtline string, opt ...interface{}) (string, error) {
	args := []interface{}{}
	opts := []runOption{}
	watchers := []watcherOption{}
	for _, arg := range opt {
		var f runOption
		if reflect.TypeOf(arg).ConvertibleTo(reflect.TypeOf(f)) {
			opts = append(opts, arg.(runOption))
		} else {
			args = append(args, arg)
		}
	}
	line := fmt.Sprintf(fmtline, args...)

	cmd := exec.Command("bash", "-c", line)
	log.Debug("Running command", zap.String("cmd", line), zap.String("dir", cmd.Dir))

	for _, opt := range opts {
		opt(cmd)
	}

	stderr := bytes.Buffer{}
	if cmd.Stderr == nil {
		cmd.Stderr = &stderr
	} else {
		cmd.Stderr = io.MultiWriter(cmd.Stderr, &stderr)
	}

	stdout := bytes.Buffer{}
	if cmd.Stdout == nil {
		cmd.Stdout = &stderr
	} else {
		cmd.Stdout = io.MultiWriter(cmd.Stdout, &stderr)
	}

	err := func() error {
		err := cmd.Start()
		if err != nil {
			return err
		}

		for _, o := range watchers {
			o(cmd)
		}

		return cmd.Wait()
	}()

	if err != nil {
		log.Error("Command failed",
			zap.String("cmd", line),
			zap.Error(err),
			zap.ByteString("stderr", stderr.Bytes()),
			zap.ByteString("stdout", stdout.Bytes()),
		)
		return "", err
	}

	log.Info("Command finished", zap.String("cmd", line))
	return stdout.String(), nil
}

func MustRun(fmtline string, opt ...interface{}) string {
	return unwrap(Run(fmtline, opt...))
}

func fetch(url, branch, output string) error {
	log.Info("Downloading repo", zap.String("url", url), zap.String("branch", branch), zap.String("dest", output))

	_ = os.RemoveAll(output)
	_, err := Run("git clone %s --branch=%s %s", url, branch, output)
	if err != nil {
		log.Error("Failed to download repo",
			zap.Error(err),
			zap.String("url", url),
			zap.String("branch", branch),
		)
	} else {
		log.Info("Downloaded repo", zap.String("url", url), zap.String("branch", branch))
	}
	return err
}

func Exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func FetchSubmit(group, project, task, dest string, nocache bool) error {
	output := fmt.Sprintf("%s/%s/%s", dest, project, task)

	exists, err := Exists(output)
	if !nocache && exists && err == nil {
		return nil
	}

	return fetch(
		fmt.Sprintf("git@gitlab.cpp-hse.net:%s/%s.git", group, project),
		fmt.Sprintf("submits/%s", task),
		output,
	)
}

func FetchSubmits(args *Args) (map[string]*models.User, error) {
	nmt, err := notmanytask.NewClient(args.Endpoint, os.Getenv("NOTMANYTASK_TOKEN"))
	if err != nil {
		return nil, err
	}

	users, err := nmt.LoadUsers(args.Group)
	if err != nil {
		return nil, err
	}
	userByGitlabLogin := make(map[string]*models.User)
	for i := range users {
		if login := users[i].GitlabLogin; login != nil {
			userByGitlabLogin[*users[i].GitlabLogin] = users[i]
		}
	}

	standings, err := nmt.LoadStandings(args.Group)
	if err != nil {
		return nil, err
	}

	g := errgroup.Group{}
	g.SetLimit(20)
	count := 0

	res := make(map[string]*models.User)
	for _, user := range standings.Users {
		for _, grp := range user.Groups {
			for _, task := range grp.Tasks {
				if task.Task != args.TaskName {
					continue
				}

				if task.Status != scorer.TaskStatusSuccess || task.Score <= 0 {
					log.Info("Skipping user",
						zap.String("login", user.User.GitlabLogin),
						zap.String("task_status", task.Status),
						zap.Float64("task_score", task.Score),
					)
					continue
				}

				prj := user.User.GitlabProject
				name := task.Task
				path := fmt.Sprintf("%s/%s/%s", "solutions", prj, name)
				res[path] = userByGitlabLogin[user.User.GitlabLogin]
				g.Go(func() error {
					return FetchSubmit(args.GitlabGroup, prj, name, "solutions", args.NoCache)
				})
				count += 1
			}
		}
	}

	log.Info("Waiting for fetchers to complete", zap.Int("count", count))

	err = g.Wait()
	if err != nil {
		return nil, err
	}
	return res, nil
}

type solutionInfo struct {
	binary string
	user   *models.User
}

func BuildSubmits(args *Args) (map[string]solutionInfo, error) {
	solutions, err := FetchSubmits(args)
	if err != nil {
		return nil, err
	}

	err = fetch("git@gitlab.com:danlark/cpp-advanced-hse.git", "main", "repo")
	if err != nil {
		return nil, err
	}

	g := errgroup.Group{}
	g.SetLimit(50)

	bins := make(map[string]solutionInfo)

	for s, u := range solutions {
		solution := s
		bin := fmt.Sprintf("bins/%s/%s", solution, args.TaskTarget)
		bins[solution] = solutionInfo{bin, u}
		g.Go(func() error {
			build := fmt.Sprintf("build/%s", solution)
			MustRun("mkdir -p %s", build)
			MustRun("rsync -a repo/ %s", build)
			MustRun("rsync -a %s/ %s/tasks", solution, build)
			MustRun("rm -rf build", WithDir(build))
			MustRun("cmake -B build -DCMAKE_BUILD_TYPE=ASAN", WithDir(build))
			MustRun("cmake --build build --target %s --parallel 4", args.TaskTarget, WithDir(build))
			MustRun("mkdir -p bins/%s", solution)
			MustRun("cp %s/build/%s %s", build, args.TaskTarget, bin)

			log.Info("Built solution", zap.String("solution", solution))
			return nil
		})
	}

	err = g.Wait()
	if err != nil {
		return nil, err
	}

	return bins, nil
}

const BIGREDEYE = 170494590

func RunFuzzing(args *Args) (err error) {
	bot, err := NewBot(os.Getenv("TELEGRAM_TOKEN"), log.Named("tgbot"))
	if err != nil {
		return err
	}
	bot.NewMessage(BIGREDEYE).Escaped("Building submits for task %s: ", args.TaskName).Send()

	defer func() {
		if perr := recover(); perr != nil {
			bot.NewMessage(BIGREDEYE).Escaped("Fuzzer for task %s panicked: %+v", args.TaskName, perr).Send()
		} else if err != nil {
			bot.NewMessage(BIGREDEYE).Escaped("Fuzzer for task %s failed: %s", args.TaskName, err.Error()).Send()
		} else {
			bot.NewMessage(BIGREDEYE).Escaped("Fuzzer for task %s finished", args.TaskName).Send()
		}
	}()

	bins, err := BuildSubmits(args)
	if err != nil {
		log.Error("Failed to build submits", zap.Error(err))
		return err
	}

	wg := sync.WaitGroup{}
	wg.Add(len(bins))

	stats := make(map[string]*bool)
	running := atomic.NewInt32(0)
	failed := atomic.NewInt32(0)
	succeeded := atomic.NewInt32(0)
	done := make(chan any)

	bot.NewMessage(BIGREDEYE).Escaped("Start fuzzing task %s (%d submits)", args.TaskName, len(bins)).Send()

	for k, v := range bins {
		finished := false
		stats[k] = &finished

		go func(solution string, info solutionInfo) {
			running.Add(1)
			defer running.Sub(1)
			defer wg.Done()

			start := time.Now()
			l := log.With(zap.String("solution", solution))
			l.Info("Start fuzzing solution")

			_, err := Run(
				"%s %s -fork=%d -timeout=600 -max_total_time=%d -reload=1",
				unwrap(filepath.Abs(info.binary)),
				unwrap(filepath.Abs(args.Corpus)),
				args.Jobs,
				int(args.Timeout.Seconds()),

				WithStderr(fmt.Sprintf("logs/%s.err", solution)),
				WithStdout(fmt.Sprintf("logs/%s.out", solution)),
				WithDir(fmt.Sprintf("fuzzcwd/%s", solution)),
			)

			delta := time.Since(start)

			userLink := "<unknown user>"
			if info.user != nil {
				userLink = fmt.Sprintf("[%s %s](tg://user?id=%d)", info.user.FirstName, info.user.LastName, *info.user.TelegramID)
			}

			if err != nil {
				l.Error("Solution failed", zap.Error(err), zap.Duration("duration", delta))
				failed.Add(1)
				bot.
					NewMessage(BIGREDEYE).
					Escaped("❌ Solution of task %s from user %s (", args.TaskName, *info.user.GitlabLogin).
					Raw(userLink).
					Escaped(") failed in %s, running %d/%d", delta, running.Load()-1, len(bins)).
					Send()
			} else {
				finished = true
				l.Info("Solution finished")
				succeeded.Add(1)
				bot.
					NewMessage(BIGREDEYE).
					Escaped("✅ Solution of task %s from user %s (", args.TaskName, *info.user.GitlabLogin).
					Raw(userLink).
					Escaped(") passed in %s, running %d/%d", delta, running.Load()-1, len(bins)).
					Send()
			}
		}(k, v)
	}

	go func() {
		tick := time.Tick(time.Minute)
		for {
			select {
			case <-done:
				return
			case <-tick:
			}

			log.Info("Still running",
				zap.Int32("running", running.Load()),
				zap.Int32("failed", failed.Load()),
				zap.Int32("succeeded", succeeded.Load()),
			)
		}
	}()

	log.Info("Started fuzzing workers", zap.Int("count", len(bins)))

	wg.Wait()
	close(done)

	for solution, ok := range stats {
		if *ok {
			fmt.Printf("Solution %s completed successfully!\n", solution)
		} else {
			fmt.Printf("Solution %s failed\n", solution)
		}
	}

	return nil
}

func RunBench(args *Args) (err error) {
	bot, err := NewBot(os.Getenv("TELEGRAM_TOKEN"), log.Named("tgbot"))
	if err != nil {
		return err
	}
	bot.NewMessage(BIGREDEYE).Escaped("Building submits for task %s: ", args.TaskName).Send()

	defer func() {
		if perr := recover(); perr != nil {
			bot.NewMessage(BIGREDEYE).Escaped("Bench for task %s panicked: %+v", args.TaskName, perr).Send()
		} else if err != nil {
			bot.NewMessage(BIGREDEYE).Escaped("Bench for task %s failed: %s", args.TaskName, err.Error()).Send()
		} else {
			bot.NewMessage(BIGREDEYE).Escaped("Bench for task %s finished", args.TaskName).Send()
		}
	}()

	bins, err := BuildSubmits(args)
	if err != nil {
		log.Error("Failed to build submits", zap.Error(err))
		return err
	}

	failed := atomic.NewInt32(0)
	succeeded := atomic.NewInt32(0)

	bot.NewMessage(BIGREDEYE).Escaped("Start bench task %s (%d submits)", args.TaskName, len(bins)).Send()

	for solution, info := range bins {
		start := time.Now()
		l := log.With(zap.String("solution", solution))
		l.Info("Start benching solution")

		out, err := Run(
			"%s %s",
			unwrap(filepath.Abs(info.binary)),
			unwrap(filepath.Abs(args.Corpus)),

			WithStdin(args.BenchStdin),
			WithStderr(fmt.Sprintf("logs/%s.err", solution)),
			WithStdout(fmt.Sprintf("logs/%s.out", solution)),
			WithDir(fmt.Sprintf("benchcwd/%s", solution)),
		)

		delta := time.Since(start)

		userLink := "<unknown user>"
		if info.user != nil {
			userLink = fmt.Sprintf("[%s %s](tg://user?id=%d)", info.user.FirstName, info.user.LastName, *info.user.TelegramID)
		}

		if err != nil {
			l.Error("Solution failed", zap.Error(err), zap.Duration("duration", delta))
			failed.Add(1)
			bot.
				NewMessage(BIGREDEYE).
				Escaped("❌ Solution of task %s from user %s (", args.TaskName, *info.user.GitlabLogin).
				Raw(userLink).
				Escaped(") failed in %s, %d/%d done", delta, failed.Load()+succeeded.Load(), len(bins)).
				Send()
		} else {
			l.Info("Solution finished", zap.String("stdout", out))
			succeeded.Add(1)
			bot.
				NewMessage(BIGREDEYE).
				Escaped("✅ Solution of task %s from user %s (", args.TaskName, *info.user.GitlabLogin).
				Raw(userLink).
				Escaped(") passed in %s, %d/%d done", delta, failed.Load()+succeeded.Load(), len(bins)).
				Send()
		}
	}

	log.Info("Done benching", zap.Int32("failed", failed.Load()), zap.Int32("succeeded", succeeded.Load()))

	return nil
}

type Args struct {
	NoCache     bool
	GitlabGroup string
	Group       string
	Endpoint    string
	TaskName    string
	MainRepo    string
	TaskTarget  string
	Corpus      string
	Timeout     time.Duration
	Jobs        int
	BenchStdin  string
}

var (
	args Args

	RootCmd = &cobra.Command{
		Use:   "fuzz",
		Short: "Run fuzz tests",
	}

	FetchCmd = &cobra.Command{
		Use:   "fetch",
		Short: "Fetch submits",
		RunE: func(cmd *cobra.Command, _args []string) error {
			_, _ = cmd, _args
			_, err := FetchSubmits(&args)
			return err
		},
	}

	BuildCmd = &cobra.Command{
		Use:   "build",
		Short: "Build submits",
		RunE: func(cmd *cobra.Command, _args []string) error {
			_, _ = cmd, _args
			_, err := BuildSubmits(&args)
			return err
		},
	}

	RunCmd = &cobra.Command{
		Use:   "run",
		Short: "Fetch, build & run submits",
		RunE: func(cmd *cobra.Command, _args []string) error {
			_, _ = cmd, _args
			return RunFuzzing(&args)
		},
	}

	BenchCmd = &cobra.Command{
		Use:   "bench",
		Short: "Bench submits",
		RunE: func(cmd *cobra.Command, _args []string) error {
			_, _ = cmd, _args
			return RunBench(&args)
		},
	}
)

func initLogging() {
	config := zap.NewDevelopmentConfig()
	config.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	config.EncoderConfig.ConsoleSeparator = " "
	config.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout(time.StampMilli)
	log = unwrap(config.Build())
}

func initCommands() {
	RootCmd.PersistentFlags().BoolVar(&args.NoCache, "no-cache", false, "Do not cache submits / repos")
	RootCmd.PersistentFlags().StringVar(&args.Endpoint, "endpoint", "https://cpp-hse.net", "Scoring system endpoint")
	RootCmd.PersistentFlags().StringVar(&args.GitlabGroup, "gitlab-group", "cpp-advanced-hse-2022", "Gitlab group name")
	RootCmd.PersistentFlags().StringVar(&args.Group, "group", "hse", "Notmanytask group name")
	RootCmd.PersistentFlags().StringVar(&args.TaskName, "task", "", "Task name")
	RootCmd.PersistentFlags().StringVar(&args.TaskTarget, "target", "", "Build target")
	RootCmd.PersistentFlags().StringVar(&args.Corpus, "corpus", "corpus", "Path to the corpus")
	RootCmd.PersistentFlags().StringVar(&args.BenchStdin, "bench-stdin", "", "Path to the bench stdin")
	RootCmd.PersistentFlags().DurationVar(&args.Timeout, "timeout", time.Hour*24, "Fuzzing timeout")
	RootCmd.PersistentFlags().IntVar(&args.Jobs, "jobs", 4, "Number of fuzzing jobs per solution")

	RootCmd.AddCommand(FetchCmd)
	RootCmd.AddCommand(BuildCmd)
	RootCmd.AddCommand(RunCmd)
	RootCmd.AddCommand(BenchCmd)
}

func init() {
	initLogging()
	initCommands()
}

func main() {
	if err := RootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Command failed: %s", err.Error())
		os.Exit(1)
	}
}
