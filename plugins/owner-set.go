package plugins

import (
	"context"
	"fmt"
	"strings"
	"template-go/config"
	"template-go/store"
)

var statusInfo = map[string]string{
	"public": "groups & private chats can use the bot",
	"ponly":  "private chats only",
	"gonly":  "groups only",
	"self":   "owner and bot only in private chat",
}

func init() {
	Register(&Plugin{
		Command:     []string{"set"},
		Description: "Change bot mode: public, ponly, gonly, or self",
		Usage: "{p}set public\n" +
			"{p}set self --gc [on|off]  — mode self hanya untuk grup ini\n" +
			"{p}set public --gc         — balikin grup ini ke public",
		Category: "owner",
		Handler:  ownerSetHandler,
	})
}

// setRequest is one parsed `.set` invocation. Flags accept any number of leading
// dashes: `--gc`, `-gc`, and bare `gc` all mean the same thing, because the
// double-dash form is what people type for abbreviations.
type setRequest struct {
	mode  string // public | ponly | gonly | self
	group bool   // per-group flag present
	on    *bool  // flag value when given (on/off), nil to toggle
}

// parseSetRequest tokenises the argument list. It returns ok=false when the text
// is not a shape this command understands.
func parseSetRequest(req string) (setRequest, bool) {
	var out setRequest
	for _, raw := range strings.Fields(strings.ToLower(strings.TrimSpace(req))) {
		token := strings.TrimLeft(raw, "-")
		switch token {
		case "":
			continue
		case "gc", "grup", "group":
			out.group = true
		case "on", "enable", "enabled", "1":
			v := true
			out.on = &v
		case "off", "disable", "disabled", "0":
			v := false
			out.on = &v
		default:
			if out.mode != "" {
				return setRequest{}, false
			}
			out.mode = token
		}
	}
	return out, true
}

func ownerSetHandler(_ context.Context, c *Ctx) error {
	if !c.IsOwner {
		return nil
	}
	req, ok := parseSetRequest(c.Q)
	if !ok {
		return c.Replyf("Format tidak dikenal.\n%s", setUsage(c))
	}

	// Per-group self mode: only the owner may use commands in THIS group. The DB
	// row is keyed on the group JID itself.
	if req.group {
		if !c.IsGroup {
			return c.Reply("Mode self per-grup hanya bisa diset dari dalam grup.")
		}
		// `.set self --gc` toggles; `.set self --gc on|off` is explicit.
		// `.set public --gc` is the "back to normal" form: status public and this
		// group loses the restriction.
		switch req.mode {
		case "", "self", "public":
		default:
			return c.Replyf("Per-grup hanya untuk self atau public.\n%s", setUsage(c))
		}
		on := false
		switch {
		case req.mode == "public":
			on = false
		case req.on != nil:
			on = *req.on
		default:
			on = !store.IsSelfGroup(c.Chat.String())
		}
		store.SetSelfGroup(c.Chat.String(), on)
		state := "OFF — semua anggota grup bisa pakai bot"
		if on {
			state = "ON — hanya owner (dan bot) yang bisa pakai command di grup ini"
		}
		if req.mode == "public" {
			return c.Replyf("Self mode grup ini: %s\n(bot tetap `%s`)", state, config.Get().Status)
		}
		return c.Replyf("Self mode grup ini: %s", state)
	}

	if req.mode == "" {
		return c.Reply(setUsage(c))
	}
	valid := map[string]string{
		"public": "public", "pconly": "ponly", "ponly": "ponly",
		"gconly": "gonly", "gonly": "gonly", "self": "self", "selfonly": "self",
	}
	next, known := valid[req.mode]
	if !known {
		return c.Replyf("Status tidak dikenal.\n%s", setUsage(c))
	}
	cfg := config.Get()
	if next == cfg.Status {
		return c.Replyf("Bot status sudah \"%s\" (%s).", next, statusInfo[next])
	}
	config.Update(func(conf *config.Config) { conf.Status = next })
	return c.Replyf("Bot status diubah ke \"%s\" (%s).", next, statusInfo[next])
}

// setUsage is the single help block for this command.
func setUsage(c *Ctx) string {
	return fmt.Sprintf("⚙️ *Mode bot*\n\n"+
		"Status global:\n"+
		"▸ %[1]sset public — grup & chat pribadi\n"+
		"▸ %[1]sset ponly — chat pribadi saja\n"+
		"▸ %[1]sset gonly — grup saja\n"+
		"▸ %[1]sset self — owner & bot saja\n\n"+
		"Per-grup (jalankan di dalam grup):\n"+
		"▸ %[1]sset self --gc — toggle self khusus grup ini\n"+
		"▸ %[1]sset self --gc on|off — eksplisit\n"+
		"▸ %[1]sset public --gc — lepas lagi, grup ini kembali public\n\n"+
		"Flag boleh pakai satu atau dua strip: --gc, -gc, gc.",
		c.Prefix)
}

// isHelpArg reports whether a command argument asks for help. Dashes are
// optional, because both `-help` and `help` are common.
func isHelpArg(arg string) bool {
	switch strings.TrimLeft(strings.ToLower(strings.TrimSpace(arg)), "-") {
	case "help", "h", "?", "usage", "cara", "bantuan":
		return true
	}
	return false
}
