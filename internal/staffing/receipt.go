package staffing

// DocumentTexts maps the rule documents the member received to their text.
// An empty document still belongs to the receipt.
func (r Receipt) DocumentTexts() map[string]string {
	out := make(map[string]string, len(r.Input.Docs))
	for _, doc := range r.Input.Docs {
		out[doc.Path] = doc.Text
	}
	return out
}

// KnowsStart reports whether both process fingerprints were recorded.
func (r Receipt) KnowsStart() bool { return r.Input.Start != "" && r.Input.Env != "" }

// ChangedStart reports which recorded fingerprints now differ. An old receipt
// without a fingerprint cannot identify drift in that part of the start.
func (r Receipt) ChangedStart(start, environment string) (bool, bool) {
	return r.Input.Start != "" && r.Input.Start != start, r.Input.Env != "" && r.Input.Env != environment
}

// matches reports whether the configured worker profile still has the same
// identity and process fingerprints as at launch.
func (w WorkerProfileAtLaunch) matches(profile, start, environment string) bool {
	return w.Profile == profile && w.Start == start && w.Env == environment
}
