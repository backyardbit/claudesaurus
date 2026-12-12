//go:build darwin

package cef

import "github.com/backyardbit/claudesaurus/go/internal/term"

type menuState struct{}

func (h *Host) onContextMenu(ContextMenu)          {}
func (h *Host) withMenu(f Frame) Frame             { return f }
func (h *Host) menuPointer(e term.MouseEvent) bool { return false }
func (h *Host) closeMenu()                         {}
