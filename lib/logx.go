package lib

import (
	"fmt"

	"github.com/fatih/color"
)

// DebugEnabled toggles verbose logs — set from main via the --debug flag.
var DebugEnabled = false

var tagColors = map[string]*color.Color{
	"cmd":     color.New(color.FgHiGreen, color.Bold),
	"msg":     color.New(color.FgWhite),
	"img":     color.New(color.FgHiBlue),
	"vid":     color.New(color.FgHiBlue),
	"doc":     color.New(color.FgHiBlue),
	"sticker": color.New(color.FgHiMagenta),
	"audio":   color.New(color.FgYellow),
	"react":   color.New(color.FgHiYellow),
	"self":    color.New(color.FgHiCyan),
	"SYSTEM":  color.New(color.FgHiRed, color.Bold),
	"SESSION": color.New(color.FgHiCyan, color.Bold),
	"QR":      color.New(color.FgHiCyan),
	"PAIRING": color.New(color.FgHiCyan),
	"CACHE":   color.New(color.FgHiBlack),
	"CONFIG":  color.New(color.FgHiYellow),
	"SPAM":    color.New(color.FgHiRed, color.Bold),
	"BAN":     color.New(color.FgHiRed),
	"OWNER":   color.New(color.FgHiMagenta),
	"ERROR":   color.New(color.FgRed, color.Bold),
	"DEBUG":   color.New(color.FgHiBlack),
}

// LogTag prints a colored "[tag]" followed by the formatted message.
// Unknown tags fall back to plain output.
func LogTag(tag, format string, a ...any) {
	c, ok := tagColors[tag]
	if !ok {
		c = color.New(color.Reset)
	}
	c.Printf("[%s] ", tag)
	fmt.Printf(format+"\n", a...)
}

// Debugf prints a gray debug line only when --debug is enabled.
func Debugf(format string, a ...any) {
	if !DebugEnabled {
		return
	}
	color.New(color.FgHiBlack).Printf("[DEBUG] ")
	fmt.Printf(format+"\n", a...)
}
