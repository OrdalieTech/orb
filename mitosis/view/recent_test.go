package view

import (
	"strconv"
	"time"
)

// recentBase dates the test conversations as recent: Home lists the last 30 days by itself, and
// the fixtures' small numbers keep their order on top of it.
var recentBase = time.Now().UnixMilli()

func recentMs(n int64) string { return strconv.FormatInt(recentBase+n, 10) }
