package main

import (
	"sync"
	"time"
)

// TGIF and BrandMeister may block the address of a house that insists after being refused,
// and DMRGateway tries again every 10 seconds, forever. After some refusals in a row it is
// stopped and only tries again after some minutes. Saving the protocol tries at once.

const refusedLimit = 6

var refusedWaits = []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute}

type serverRefusals struct {
	mu     sync.Mutex
	n      int // in a row
	round  int
	reason string
	until  time.Time
}

var refusals serverRefusals

func (s *serverRefusals) clear() {
	s.mu.Lock()
	s.n, s.round, s.reason, s.until = 0, 0, "", time.Time{}
	s.mu.Unlock()
}

func (s *serverRefusals) record(l gatewayLink) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case l.State == linkConnected:
		s.n, s.round = 0, 0
	case l.Failed && (l.Reason == "login" || l.Reason == "auth" || l.Reason == "config"):
		s.n++
		s.reason = l.Reason
	}
}

func (s *serverRefusals) left() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(0, int(time.Until(s.until).Seconds()))
}

func (s *serverRefusals) waiting() bool { return s.left() > 0 }

func (s *serverRefusals) why() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

// due tells if it is time to stop insisting, and for how long.
func (s *serverRefusals) due() (time.Duration, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.n < refusedLimit {
		return 0, "", false
	}
	wait := refusedWaits[min(s.round, len(refusedWaits)-1)]
	s.n, s.round, s.until = refusedLimit/2, s.round+1, time.Now().Add(wait)
	return wait, s.reason, true
}

// pause is called by superviseGateways. With a second network in the same gateway nothing is
// stopped: the other one may be working.
func (s *serverRefusals) pause(c Config, gw string) bool {
	if gw != "DMRGateway" || ownKeyNetwork(c.NetworkKind, c.ServerAddress) == "" || c.DMRNet2Enabled && c.DMRSlot == "both" {
		return false
	}
	if s.waiting() {
		return true
	}
	wait, why, yes := s.due()
	if !yes {
		return false
	}
	netLog("servidor %s recusou a entrada (%s); nova tentativa em %.0f minutos, para não ser bloqueado", c.ServerName, why, wait.Minutes())
	_, _ = run(5*time.Second, "killall", gw)
	linkChanged()
	return true
}
