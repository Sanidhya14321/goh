package runtime

import (
	"errors"

	"github.com/Sanidhya14321/goh/internal/core"
)

// maxSteering bounds messages waiting for the next request.
const maxSteering = 5

// Steer sends text into the active run. It is committed as a user message
// before the run's next model request, so it never lands inside a tool batch
// (phase review P1-5). Safe to call from another goroutine.
func (a *Agent) Steer(text string) error {
	if a.RemoteSteer != nil {
		return a.RemoteSteer(text)
	}
	a.steerMu.Lock()
	defer a.steerMu.Unlock()
	switch {
	case !a.steerOpen:
		return errors.New("no run is active")
	case len(a.steering) >= maxSteering:
		return errors.New("steering queue is full")
	}
	a.steering = append(a.steering, text)
	return nil
}

func (a *Agent) openSteering(open bool) {
	a.steerMu.Lock()
	a.steerOpen = open
	if !open {
		a.steering = nil // only after cancellation or a failure: a completed run answers pending messages first
	}
	a.steerMu.Unlock()
}

func (a *Agent) steeringPending() bool {
	a.steerMu.Lock()
	defer a.steerMu.Unlock()
	return len(a.steering) > 0
}

func (a *Agent) deliverSteering() error {
	a.steerMu.Lock()
	pending := a.steering
	a.steering = nil
	a.steerMu.Unlock()
	for _, text := range pending {
		if e := a.commit(core.Message{Role: "user", Content: text}); e != nil {
			return e
		}
		a.event("steering_delivered", map[string]any{"chars": len(text)})
	}
	return nil
}
