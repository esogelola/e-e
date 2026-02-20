package config

import (
	"os"
	"path/filepath"

	"github.com/spf13/viper"
)

type Config struct {
	Polymarket PolymarketConfig `yaml:"polymarket" mapstructure:"polymarket"`
	Exchange   ExchangeConfig   `yaml:"exchange" mapstructure:"exchange"`
	Display    DisplayConfig    `yaml:"display" mapstructure:"display"`
	Logging    LogConfig        `yaml:"logging" mapstructure:"logging"`
}

type PolymarketConfig struct {
	GammaURL string `yaml:"gamma_url" mapstructure:"gamma_url"`
	WSURL    string `yaml:"ws_url" mapstructure:"ws_url"`
	APIKey   string `yaml:"api_key" mapstructure:"api_key"`
}

type ExchangeConfig struct {
	Provider string `yaml:"provider" mapstructure:"provider"`
	WSURL    string `yaml:"ws_url" mapstructure:"ws_url"`
	Symbol   string `yaml:"symbol" mapstructure:"symbol"`
}

type DisplayConfig struct {
	RefreshMs int `yaml:"refresh_ms" mapstructure:"refresh_ms"`
}

type LogConfig struct {
	Level string `yaml:"level" mapstructure:"level"`
	Path  string `yaml:"path" mapstructure:"path"`
}

func Load(cfgFile string) (*Config, error) {
	v := viper.New()

	// Defaults.
	v.SetDefault("polymarket.gamma_url", "https://gamma-api.polymarket.com")
	v.SetDefault("polymarket.ws_url", "wss://ws-subscriptions-clob.polymarket.com/ws/market")
	v.SetDefault("polymarket.api_key", "")
	v.SetDefault("exchange.provider", "coinbase")
	v.SetDefault("exchange.ws_url", "wss://ws-feed.exchange.coinbase.com")
	v.SetDefault("exchange.symbol", "BTC-USD")
	v.SetDefault("display.refresh_ms", 500)
	v.SetDefault("logging.level", "info")
	v.SetDefault("logging.path", "./logs")

	if cfgFile != "" {
		v.SetConfigFile(cfgFile)
	} else if envCfg := os.Getenv("EE_CONFIG"); envCfg != "" {
		v.SetConfigFile(envCfg)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")
		if home, err := os.UserHomeDir(); err == nil {
			v.AddConfigPath(filepath.Join(home, ".ee"))
		}
	}

	// Read config — not an error if no file found.
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, err
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
