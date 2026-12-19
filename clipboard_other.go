//go:build !darwin

package main

import "snipgo/internal/cliplog"

func boardChange() int                { return 0 }
func readBoard(string) cliplog.Sample { return cliplog.Sample{} }
func frontPID() int32                 { return 0 }
func activatePasteTarget(int32) bool  { return false }
func sendPaste(int32)                 {}
