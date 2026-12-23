package native

import "sync/atomic"

var serveConfigJSON atomic.Pointer[string]

var serveStop = make(chan string, 1)

// SetServeConfig records the `geblang serve` settings the generated driver reads through servenative.config.
func SetServeConfig(configJSON string) { serveConfigJSON.Store(&configJSON) }

func ServeConfig() (string, bool) {
	cfg := serveConfigJSON.Load()
	if cfg == nil {
		return "", false
	}
	return *cfg, true
}

// RequestServeStop wakes the driver's servenative.awaitStop with reason; a pending request is kept, not replaced.
func RequestServeStop(reason string) {
	select {
	case serveStop <- reason:
	default:
	}
}

func AwaitServeStop() string { return <-serveStop }
