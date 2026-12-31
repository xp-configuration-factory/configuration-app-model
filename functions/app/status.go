package main

// statusOf is the XR's status by field path. An App has none of its own: its
// status is what Crossplane writes, the conditions.
func statusOf(*input) map[string]any { return nil }
