package config

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Hook phases and events accepted under "hooks" in .groverc.json.
const (
	HookBefore = "before"
	HookAfter  = "after"

	EventCreate = "create"
	EventReview = "review"
	EventRemove = "remove"
)

// EventHooks holds the commands for each event in one phase.
type EventHooks struct {
	Create HookCommands `json:"create,omitempty"`
	Review HookCommands `json:"review,omitempty"`
	Remove HookCommands `json:"remove,omitempty"`
}

// Hooks is the "hooks" block: commands that run before and after an event.
type Hooks struct {
	Before EventHooks `json:"before,omitzero"`
	After  EventHooks `json:"after,omitzero"`
}

// For returns the commands registered for event.
func (e EventHooks) For(event string) HookCommands {
	switch event {
	case EventCreate:
		return e.Create
	case EventReview:
		return e.Review
	case EventRemove:
		return e.Remove
	}
	return nil
}

func (e EventHooks) isEmpty() bool {
	return len(e.Create) == 0 && len(e.Review) == 0 && len(e.Remove) == 0
}

// HooksFor returns the commands for phase (HookBefore or HookAfter) and event.
func (c Config) HooksFor(phase, event string) HookCommands {
	if c.Hooks == nil {
		return nil
	}
	if phase == HookBefore {
		return c.Hooks.Before.For(event)
	}
	return c.Hooks.After.For(event)
}

// A misspelled phase or event would silently disable a before hook that is
// meant to block a command, so unknown names are errors.
func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (h *Hooks) UnmarshalJSON(data []byte) error {
	type plain Hooks
	var p plain
	if err := decodeStrict(data, &p); err != nil {
		return fmt.Errorf("hooks: %w (allowed: before, after)", err)
	}
	*h = Hooks(p)
	return nil
}

func (e *EventHooks) UnmarshalJSON(data []byte) error {
	type plain EventHooks
	var p plain
	if err := decodeStrict(data, &p); err != nil {
		return fmt.Errorf("hooks: %w (allowed: create, review, remove)", err)
	}
	*e = EventHooks(p)
	return nil
}

// normalizedHooks returns nil when no hook is set, so an empty block leaves
// the setup hash unchanged.
func normalizedHooks(h *Hooks) *Hooks {
	if h == nil || (h.Before.isEmpty() && h.After.isEmpty()) {
		return nil
	}
	out := *h
	return &out
}
