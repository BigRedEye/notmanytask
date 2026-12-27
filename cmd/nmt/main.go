package main

import (
	"cmp"
	"fmt"
	"os"
	"time"

	"github.com/bigredeye/notmanytask/pkg/client/notmanytask"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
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

// version is set at build time: -ldflags "-X main.version=v1.2.3"
var version = "dev"

var (
	endpoint string

	rootCmd = &cobra.Command{
		Use:     "nmt",
		Short:   "Notmanytask client",
		Version: version,
	}

	dumpCmd = &cobra.Command{
		Use:   "dump",
		Short: "Dump various info",
	}
)

func initLogging() {
	config := zap.NewDevelopmentConfig()
	config.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	config.EncoderConfig.ConsoleSeparator = " "
	config.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout(time.StampMilli)
	log = unwrap(config.Build())
}

func newClient() (*notmanytask.Client, error) {
	token := os.Getenv("NOTMANYTASK_TOKEN")
	if token == "" {
		return nil, fmt.Errorf("set NOTMANYTASK_TOKEN to access the NMT API")
	}
	return notmanytask.NewClient(endpoint, token)
}

func initCommands() {
	rootCmd.PersistentFlags().StringVar(&endpoint, "endpoint", cmp.Or(os.Getenv("NOTMANYTASK_ENDPOINT"), "https://cpp-hse.net"), "NMT server URL")
	dumpCmd.AddCommand(makeDumpStandingsCommand())
	dumpCmd.AddCommand(makeDumpSuccessfulSubmits())
	rootCmd.AddCommand(makeGradeCommand())
	rootCmd.AddCommand(makeOverrideCommand())
	rootCmd.AddCommand(makeRenderCommand())
	rootCmd.AddCommand(makePublishCommand())
	rootCmd.AddCommand(dumpCmd)
}

func init() {
	initLogging()
	initCommands()
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
