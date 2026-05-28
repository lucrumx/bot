package moexbot

import (
	"fmt"
	"strings"
)

// FormatStartupMessage formats the startup message for Telegram.
func FormatStartupMessage(instruments []InstrumentPair, spreads []SpreadData) string {
	var sb strings.Builder

	sb.WriteString("🤖 <b>MOEX/Binance Spread Screener Started</b>\n\n")
	sb.WriteString("📊 <b>Monitoring instruments:</b>\n")

	// Create a map for quick lookup of spread data
	spreadMap := make(map[string]SpreadData)
	for _, spread := range spreads {
		spreadMap[spread.Name] = spread
	}

	for i, instr := range instruments {
		if i > 0 {
			sb.WriteString("─────────────────────────────\n")
		}

		sb.WriteString(fmt.Sprintf("<b>%s</b>\n", instr.Name))
		sb.WriteString(fmt.Sprintf("  MOEX: %s", instr.MOEXSymbol))
		if instr.BinanceSymbol != "" {
			sb.WriteString(fmt.Sprintf(" | Binance: %s", instr.BinanceSymbol))
		}
		sb.WriteString("\n")

		// Add current spread if available
		if spread, ok := spreadMap[instr.Name]; ok && spread.BinancePrice > 0 {
			sb.WriteString(fmt.Sprintf("  Spread: <b>%.2f%%</b>\n", spread.SpreadPercent))
			sb.WriteString(fmt.Sprintf("  MOEX: $%.2f | Binance: $%.2f\n", spread.MOEXPrice, spread.BinancePrice))
		} else if spread, ok := spreadMap[instr.Name]; ok {
			sb.WriteString(fmt.Sprintf("  MOEX: $%.2f (no Binance data)\n", spread.MOEXPrice))
		}
	}

	sb.WriteString("\n✅ Bot monitoring spreads every 30 seconds")

	return sb.String()
}

// FormatAlertMessage formats a spread alert for Telegram.
func FormatAlertMessage(alert SpreadAlert, spread SpreadData) string {
	var sb strings.Builder

	// Header with emoji and instrument name
	switch alert.Type {
	case AlertTypeClosed:
		sb.WriteString("🔒 <b>Spread Closed:</b> ")
	case AlertTypeOpened:
		sb.WriteString("🔓 <b>Spread Opened:</b> ")
	case AlertTypeIncrease:
		sb.WriteString("📈 <b>Spread Increased:</b> ")
	case AlertTypeDecrease:
		sb.WriteString("📉 <b>Spread Decreased:</b> ")
	}

	sb.WriteString(fmt.Sprintf("<b>%s</b>\n\n", alert.InstrumentName))

	// Current spread info
	if spread.BinancePrice > 0 {
		sb.WriteString(fmt.Sprintf("📊 <b>Current Spread:</b> %.2f%%\n", spread.SpreadPercent))
		sb.WriteString(fmt.Sprintf("💰 <b>MOEX:</b> %s - $%.2f\n", spread.MOEXSymbol, spread.MOEXPrice))
		sb.WriteString(fmt.Sprintf("💰 <b>Binance:</b> %s - $%.2f\n\n", spread.BinanceSymbol, spread.BinancePrice))
	}

	// Alert message
	sb.WriteString(fmt.Sprintf("ℹ️ %s", alert.Message))

	// Arbitrage direction (if spread is open)
	if alert.Type == AlertTypeOpened || (alert.Type != AlertTypeClosed && spread.BuyExchange != "" && spread.SellExchange != "") {
		sb.WriteString(fmt.Sprintf("\n\n💡 <b>Arbitrage:</b> Buy %s → Sell %s", spread.BuyExchange, spread.SellExchange))
	}

	return sb.String()
}
