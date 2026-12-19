package compaction

import (
	"gcode/internal/model"
	"slices"
)

func retainReferencedImages(before, after []model.Message) []model.Message {
	originals := make(map[string]model.Image)
	for _, message := range before {
		if !message.IsError {
			for _, picture := range message.Images {
				originals[picture.ContentHash()] = picture
			}
		}
	}
	available := make(map[string]bool)
	for _, message := range after {
		if !message.IsError {
			for _, picture := range message.Images {
				available[picture.ContentHash()] = true
			}
		}
	}
	after = slices.Clone(after)
	for i, message := range after {
		for _, key := range message.ImageRefs {
			if available[key] {
				continue
			}
			if picture, exists := originals[key]; exists {
				message.Images = append(slices.Clone(message.Images), picture)
				message.Text += "\nImage " + key[:16] + " restored here after context compaction."
				available[key] = true
			}
		}
		after[i] = message
	}
	return after
}
