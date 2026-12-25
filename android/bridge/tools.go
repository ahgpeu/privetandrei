//go:build tools

package bridge

// gomobile bind needs golang.org/x/mobile/bind in this module; this keeps
// `go mod tidy` from dropping it.
import _ "golang.org/x/mobile/bind"
