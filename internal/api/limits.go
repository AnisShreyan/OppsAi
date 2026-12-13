package api

import (
	"net"
	"sync"
	"time"
)

type loginAttempts struct {
	until time.Time
	count int
}

type loginLimits struct {
	mu      sync.Mutex
	clients map[string]loginAttempts
	window  loginAttempts
}

func (l *loginLimits) allow(address string, now time.Time) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.window.until) {
		l.window = loginAttempts{until: now.Add(time.Minute)}
		for key, v := range l.clients {
			if !now.Before(v.until) {
				delete(l.clients, key)
			}
		}
	}
	if l.clients == nil {
		l.clients = make(map[string]loginAttempts)
	}
	if l.window.count >= 30 {
		return false
	}
	client := l.clients[host]
	if !now.Before(client.until) {
		client = loginAttempts{until: now.Add(time.Minute)}
	}
	if client.count >= 8 {
		return false
	}
	client.count++
	l.window.count++
	l.clients[host] = client
	return true
}
