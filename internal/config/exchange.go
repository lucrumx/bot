package config

import (
	"time"
)

// WsClientConfig contains configuration for websocket client.
type WsClientConfig struct {
	BufferSize int `yaml:"buffer_size"`
}

// ByBitConfig contains configuration for ByBit exchange.
type ByBitConfig struct {
	BaseURL    string `yaml:"base_url"`
	WsBaseURL  string `yaml:"ws_base_url"`
	APIKey     string `yaml:"api_key"`
	APISecret  string `yaml:"api_secret"`
	RecvWindow int64  `yaml:"recv_window"`
}

// BingXConfig contains configuration for BingX exchange.
type BingXConfig struct {
	APIBaseURL       string `yaml:"api_base_url"`
	WSUrl            string `yaml:"ws_url"`
	WSPrivateSwapURL string `yaml:"ws_private_swap_url"`
	APIKey           string `yaml:"api_key"`
	APISecret        string `yaml:"api_secret"`
}

// MEXCConfig contains configuration for MEXC exchange.
type MEXCConfig struct {
	APIBaseURL string `yaml:"api_base_url"`
	WSUrl      string `yaml:"ws_url"`
	//WSPrivateSwapURL string `yaml:"ws_private_swap_url"`
	APIKey    string `yaml:"api_key"`
	APISecret string `yaml:"api_secret"`
}

// BotConfig contains configuration for the bot.
type BotConfig struct {
	CheckInterval         time.Duration `yaml:"check_interval"`
	StartupDelay          time.Duration `yaml:"startup_delay"`
	FilterTickersTurnover float64       `yaml:"filter_tickers_turnover"`
	PumpInterval          int           `yaml:"pump_interval"`
	TargetPriceChange     float64       `yaml:"target_price_change"`
	AlertStep             float64       `yaml:"alert_step"`
	RpsTimerInterval      int           `yaml:"rps_timer_interval"`
}

// OrderMode selects the order type used when opening arbitrage positions.
type OrderMode string

const (
	// OrderModeLimit opens both legs as limit GTC orders with watcher-based timeout cleanup.
	OrderModeLimit OrderMode = "limit"
	// OrderModeMarket opens both legs as market orders (no fill timeout watcher).
	OrderModeMarket OrderMode = "market"
)

// SidewaysBotConfig contains configuration for the sideways-market trading bot.
type SidewaysBotConfig struct {
	MaxPositions            int      `yaml:"max_positions"`
	PositionSizeUSDT        float64  `yaml:"position_size_usdt"`
	TakeProfitPct           float64  `yaml:"take_profit_pct"`
	StopLossPct             float64  `yaml:"stop_loss_pct"`
	KlineInterval           int      `yaml:"kline_interval"` // candle size in minutes
	KlineLimit              int      `yaml:"kline_limit"`    // candles loaded at bootstrap
	MinTurnover24hUSDT      float64  `yaml:"min_turnover_24h_usdt"`
	MinListingAgeDays       int      `yaml:"min_listing_age_days"`
	BBWidthThreshold        float64  `yaml:"bb_width_threshold"` // ratio: 0.05 = 5% wide bands (NOT percent)
	EntryZonePct            float64  `yaml:"entry_zone_pct"`
	Leverage                int64    `yaml:"leverage"`
	MinOrderValueUSDT       float64  `yaml:"min_order_value_usdt"`       // ByBit requires >= 5 USDT
	OrderErrorCooldown      int      `yaml:"order_error_cooldown"`       // seconds to blacklist symbol after order error
	MaxSMASlopePct          float64  `yaml:"max_sma_slope_pct"`          // max allowed drift between first/second half SMA (%)
	ExcludeSymbols          []string `yaml:"exclude_symbols"`            // symbols the bot will never trade (e.g. ["BTCUSDT","ETHUSDT"])
	BreakoutLookback        int      `yaml:"breakout_lookback"`          // candles to scan for recent breakout (0 = disabled)
	BreakoutThresholdPct    float64  `yaml:"breakout_threshold_pct"`     // wick must exceed BB by this % to count as breakout
	ShortTermSlopePct       float64  `yaml:"short_term_slope_pct"`       // max SMA drift over breakout_lookback window (%); catches gradual trends toward the band (0 = disabled)
	ADXPeriod               int      `yaml:"adx_period"`                 // ADX period (0 = disabled); requires kline_limit >= 2*adx_period+1
	ADXThreshold            float64  `yaml:"adx_threshold"`              // ADX values >= this indicate trending — suppress sideways signal (typically 20-25)
	PositionPollIntervalSec int      `yaml:"position_poll_interval_sec"` // how often to poll exchange for closed positions (seconds)
}

// ArbitrageBotConfig contains configuration for arbitration bot.
type ArbitrageBotConfig struct {
	MaxAgeMs                int64     `yaml:"max_age_ms"`
	MinSpreadPercent        float64   `yaml:"min_spread_percent"`
	PercentForCloseSpread   float64   `yaml:"percent_for_close_spread"`
	SilentMode              bool      `yaml:"silent_mode"`
	SkipExchanges           []string  `yaml:"skip_exchanges"`
	MaxSpreadPercentForOpen float64   `yaml:"max_spread_percent_for_open"`
	OrderMode               OrderMode `yaml:"order_mode"`
	// LimitFillTimeoutMs is how long the bot waits for both limit legs to fill
	// before cancelling unfilled remainder and emergency-closing partial fills.
	// Only used when OrderMode == OrderModeLimit.
	LimitFillTimeoutMs int64 `yaml:"limit_fill_timeout_ms"`
}

// ManipulationBotConfig contains configuration for spot-vs-perp manipulation detector.
type ManipulationBotConfig struct {
	Symbols            []string      `yaml:"symbols"`
	WindowSize         time.Duration `yaml:"window_size"`
	CheckInterval      time.Duration `yaml:"check_interval"`
	StartupDelay       time.Duration `yaml:"startup_delay"`
	AlertCooldown      time.Duration `yaml:"alert_cooldown"`
	MinSpotATRPct      float64       `yaml:"min_spot_atr_pct"`
	MinATRRatio        float64       `yaml:"min_atr_ratio"`
	MinPerpTurnover24h float64       `yaml:"min_perp_turnover_24h"`
	MaxSpotTurnover24h float64       `yaml:"max_spot_turnover_24h"`
	RPSTimerInterval   time.Duration `yaml:"rps_timer_interval"`
}

// FinamConfig contains configuration for Finam Trade API.
type FinamConfig struct {
	SecretKey string `yaml:"secret_key"`
}

// ExchangeConfig contains a configuration for an exchange.
type ExchangeConfig struct {
	ByBit           ByBitConfig           `yaml:"bybit"`
	BingX           BingXConfig           `yaml:"bingx"`
	MEXC            MEXCConfig            `yaml:"mexc"`
	Finam           FinamConfig           `yaml:"finam"`
	WsClient        WsClientConfig        `yaml:"ws_client"`
	Bot             BotConfig             `yaml:"bot"`
	ArbitrageBot    ArbitrageBotConfig    `yaml:"arbitration_bot"`
	ManipulationBot ManipulationBotConfig `yaml:"manipulation_bot"`
	SidewaysBot     SidewaysBotConfig     `yaml:"sideways_bot"`
}
