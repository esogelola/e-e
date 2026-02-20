package cmd

import (
	"fmt"
	"os"

	"github.com/sogemman/e-e/internal/config"
	"github.com/sogemman/e-e/internal/display"
	"github.com/spf13/cobra"
)

var (
	Version   = "0.1.0"
	cfgFile   string
	AppConfig *config.Config
)

var rootCmd = &cobra.Command{
	Use:     "ee",
	Short:   "Echo-Echo — your friendly neighborhood arbitrage agent",
	Long:    "Echo-Echo (e-e) is a financial CLI tool for observing prediction markets and crypto exchanges.",
	Version: Version,
	Run: func(cmd *cobra.Command, args []string) {
		display.PrintBanner(Version)
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: ./config.yaml)")
}

func initConfig() {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: config load error: %v\n", err)
	}
	AppConfig = cfg
}
