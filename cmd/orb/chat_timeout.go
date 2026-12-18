package main

import (
	"fmt"
	"time"
)

func chatTurnTimeout(value string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	timeout, err := time.ParseDuration(value)
	if err != nil || timeout <= 0 {
		return 0, fmt.Errorf("ORB_CHAT_TURN_TIMEOUT %q: want a positive duration such as 1h", value)
	}
	return timeout, nil
}
