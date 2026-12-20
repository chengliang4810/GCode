package main

import "gcode/internal/mobilegate"

func syntheticMirror(count int) *mirror {
	m := newMirror()
	m.state = mobilegate.Conversation(count)
	return m
}
