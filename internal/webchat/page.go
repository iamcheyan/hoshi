package webchat

import _ "embed"

// The browser chat page ships with the binary. It is a default Hoshi feature,
// available through /web start without an optional plugin.
//
//go:embed page.html
var page string
