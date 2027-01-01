package panel

// One-step pairing (3.6.1): Kharej shows its pairing token (made on first use), Iran adds a Kharej with it
// (`rift add-kharej`), and a Kharej added that way can be removed again. Pairing connects on the first working
// carrier (ICMP, then direct, then reverse) with no speed test and runs as a manager job.

import (
	"net/http"
	"strings"
)

// apiPairing: who this Kharej is paired with and whether its token exists (the token itself is a secret: POST).
func (s *Server) apiPairing(c *call) {
	tok, state := s.be.Pairing()
	c.ok(map[string]any{"made": tok != "", "state": state, "role": s.hostSnapshot().Role})
}

// apiPairingMake: action show (the token, full tier like Show token), make (first time) or rotate.
func (s *Server) apiPairingMake(c *call) {
	var in struct{ Action string }
	if c.json(&in) != nil {
		c.fail(http.StatusBadRequest, "bad request")
		return
	}
	if role := s.hostSnapshot().Role; role == "iran" {
		c.fail(http.StatusConflict, "This is the entry server; the pairing token is made on the exit server.")
		return
	}
	switch in.Action {
	case "show":
		tok, state := s.be.Pairing()
		s.audit(c, "pairing token shown", "", "ok")
		c.ok(map[string]any{"token": tok, "state": state})
	case "make", "rotate":
		args := []string{"pair-token", "--yes"}
		title := "Pairing token"
		if in.Action == "rotate" {
			args, title = []string{"pair-token", "--rotate", "--yes"}, "New pairing token"
		}
		id, err := s.jobs.run("pair", title, c.sess.User, s.be.ManagerArgv(args...))
		s.jobReply(c, "pairing token "+in.Action, "", id, err)
	default:
		c.fail(http.StatusBadRequest, "action is show, make or rotate")
	}
}

var pairCarriers = map[string]bool{
	"tls": true, "vision": true, "xhttp": true, "udp": true, "tcp": true,
	"wss": true, "ws": true, "h2": true, "h2c": true, "grpc": true,
	"stealth": true, "sudoku": true, "chameleon": true, "gre": true,
	"ipip": true, "icmp": true,
}

var pairModes = map[string]bool{
	"": true, "auto": true, "normal": true, "direct": true,
	"reverse": true, "fast": true, "anti": true, "cdn": true,
}

// apiKharejAdd: pair this Iran with the Kharej that printed TOKEN.
func (s *Server) apiKharejAdd(c *call) {
	var in struct{ Token, Test, Mode, Carrier, SNI string }
	if c.json(&in) != nil {
		c.fail(http.StatusBadRequest, "bad request")
		return
	}
	in.Token = strings.TrimSpace(in.Token)
	if !strings.HasPrefix(in.Token, "rift1:") || strings.ContainsAny(in.Token, " \n\t") {
		c.fail(http.StatusBadRequest, "Paste the pairing token the exit server shows (it starts with rift1:).")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = strings.ToLower(strings.TrimSpace(in.Test))
	}
	car := strings.ToLower(strings.TrimSpace(in.Carrier))
	if pairCarriers[mode] && car == "" {
		car, mode = mode, ""
	}
	if !pairModes[mode] {
		c.fail(http.StatusBadRequest, "unknown pairing mode")
		return
	}
	if car != "" && !pairCarriers[car] {
		c.fail(http.StatusBadRequest, "unknown pairing carrier")
		return
	}
	sni := strings.TrimSpace(in.SNI)
	if strings.ContainsAny(sni, " \n\t/") || len(sni) > 253 {
		c.fail(http.StatusBadRequest, "invalid Cloudflare domain")
		return
	}
	if mode == "cdn" && sni == "" {
		c.fail(http.StatusBadRequest, "Cloudflare domain is required for CDN pairing mode.")
		return
	}
	if s.hostSnapshot().Role == "kharej" {
		c.fail(http.StatusConflict, "This is an exit server; add exit servers on the entry server.")
		return
	}
	args := []string{"add-kharej", "--token", in.Token}
	if mode != "" && mode != "auto" && mode != "normal" {
		args = append(args, "--test", mode)
	}
	if car != "" {
		args = append(args, "--carrier", car)
	}
	if sni != "" {
		args = append(args, "--sni", sni)
	}
	args = append(args, "--yes")
	id, err := s.jobs.run("pair", "Add exit server", c.sess.User, s.be.ManagerArgv(args...))
	s.jobReply(c, "add kharej", "", id, err)
}

// apiKharejRemove: drop the pairing link to HOST. The tunnels to it keep running.
func (s *Server) apiKharejRemove(c *call) {
	for _, k := range s.kharejSnap() {
		if k.Host != c.arg[0] {
			continue
		}
		if k.Link == "" {
			c.fail(http.StatusConflict, "This exit server is paired through a tunnel of its own ("+strings.Join(k.Via, ", ")+"): forget the pairing in that tunnel's drawer.")
			return
		}
		id, err := s.jobs.run("pair", "Remove exit server "+k.Host, c.sess.User, s.be.ManagerArgv("remove-kharej", k.Host, "--yes"))
		s.jobReply(c, "remove kharej", k.Host, id, err)
		s.refreshKharej()
		return
	}
	c.fail(http.StatusNotFound, "no such the exit server")
}
