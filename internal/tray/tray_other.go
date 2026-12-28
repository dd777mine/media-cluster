//go:build !windows

package tray

import (
	"errors"

	"mediacluster/internal/icon"
)

type Tray struct{}

func New(string, func() []Item, func()) (*Tray, error) { return nil, errors.New("нет трея") }
func (*Tray) Set(icon.State, string)                   {}
func (*Tray) Notify(string, string)                    {}
func (*Tray) Close()                                   {}

func Ask(string, string) bool { return true }
func Alert(string, string)    {}
