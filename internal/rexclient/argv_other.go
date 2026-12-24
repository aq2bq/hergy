//go:build !darwin && !linux

package rexclient

func processArgv(int) ([]string, error) { return nil, errProcessArgs }
