package moexbot

import (
	"fmt"
	"strings"
)

// FormatStartupMessage formats the startup message for Telegram.
func FormatStartupMessage(instruments []InstrumentPair, _ []SpreadData) string {
	var sb strings.Builder

	sb.WriteString("🤖 <b>MOEX/Binance Spread Screener Started</b>\n\n")
	sb.WriteString("📊 <b>Monitoring:</b>\n")

	for _, instr := range instruments {
		line := fmt.Sprintf("  • %s %s", instr.Name, instr.MOEXSymbol)
		if instr.BinanceSymbol != "" {
			line += fmt.Sprintf(" / %s", instr.BinanceSymbol)
		}
		line += fmt.Sprintf(" (Δ≥%.1f%%)", instr.ChangeThresholdPercent)
		sb.WriteString(line + "\n")
	}

	sb.WriteString("\n✅ Alerts on spread change ≥ threshold")

	return sb.String()
}

// FormatAlertMessage formats a spread alert for Telegram.
func FormatAlertMessage(alert SpreadAlert, spread SpreadData) string {
	var sb strings.Builder

	switch alert.Type {
	case AlertTypeInitial:
		sb.WriteString(fmt.Sprintf("⚠️ <b>Spread detected: %s</b>\n\n", alert.InstrumentName))
		sb.WriteString(fmt.Sprintf("📊 Spread: <b>%.2f%%</b>\n", alert.CurrentSpread))

	case AlertTypeChanged:
		sb.WriteString(fmt.Sprintf("📈 <b>Spread increased: %s</b>\n\n", alert.InstrumentName))
		sb.WriteString(fmt.Sprintf("📊 <b>Was:</b> %.2f%% → <b>Now:</b> %.2f%% (+%.2f%%)\n",
			alert.PreviousSpread, alert.CurrentSpread, alert.Change))
		sb.WriteString(fmt.Sprintf("⏱ <b>Over:</b> %s\n", formatElapsed(alert.ElapsedTime)))

	case AlertTypeClosed:
		sb.WriteString(fmt.Sprintf("🔒 <b>Spread closed: %s</b>\n\n", alert.InstrumentName))
		sb.WriteString(fmt.Sprintf("📊 Spread now: %.2f%% (below %.1f%%)\n", alert.CurrentSpread, closeThreshold))
	}

	if spread.BinancePrice > 0 {
		sb.WriteString(fmt.Sprintf("💰 MOEX: $%.2f | Binance: $%.2f\n", spread.MOEXPrice, spread.BinancePrice))
	}

	if spread.BuyExchange != "" && spread.SellExchange != "" && alert.Type != AlertTypeClosed {
		sb.WriteString(fmt.Sprintf("💡 <b>Arbitrage:</b> Buy %s → Sell %s", spread.BuyExchange, spread.SellExchange))
	}

	return sb.String()
}
