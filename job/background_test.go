package job

import "github.com/nlink-jp/mcptool/serve"

// A Manager is the background work serve.Run stops and waits for.
var _ serve.Background = (*Manager[int])(nil)
