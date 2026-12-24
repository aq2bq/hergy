package rexdriver

import "errors"

type rexServerStatus struct {
	Instance string `json:"instance_id"`
}

func rexInstance(call func(string, any, any) error) (string, error) {
	var status rexServerStatus
	if err := call("server.status", struct{}{}, &status); err != nil {
		return "", err
	}
	if status.Instance == "" {
		return "", errors.New("Rex server.status did not report an instance_id")
	}
	return status.Instance, nil
}

// Instance identifies the running Rex server.
func (r *Rex) Instance() (string, error) {
	return rexFromControl(r, rexInstance)
}
