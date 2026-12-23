package harness

import "regexp"

var openCode = Driver{ready: openCodeReady}

// OpenCode draws this row once the composer can submit the bootstrap. A narrow
// terminal may display only the model.
var openCodeModelRow = regexp.MustCompile(`(?m)^[ 	]*┃[ 	]+\S[^\n]*\n[ 	]*╹▀`)

func openCodeReady(state string, capture func() (string, error)) (string, error) {
	if state == "idle" || state == "done" {
		screen, err := capture()
		if err != nil || !openCodeModelRow.MatchString(screen) {
			return "", err
		}
	}
	return state, nil
}
