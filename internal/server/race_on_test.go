//go:build race

package server

const raceOn = true // the race detector takes memory of its own: RSS limits are not checked
