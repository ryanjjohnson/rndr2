package main

import (
	crand "crypto/rand"
	"time"
)

func randomRead(b []byte) (int, error) { return crand.Read(b) }

func nowNano() int64 { return time.Now().UnixNano() }
