//go:build !darwin && !linux

package rexcmd

func processArgv(int) ([]string, error) { return nil, errProcessArgs }
