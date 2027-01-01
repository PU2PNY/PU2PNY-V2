package main

import (
	"regexp"
	"strings"
)

var boardNoise = regexp.MustCompile(`(?i)\s*\b(Rev(ision)?\s*[0-9.]+|Model|Computer)\b`)

// boardName is the short name for the corner of the panel: "Raspberry Pi 4 B",
// "Orange Pi Zero", "NanoPi NEO".
func boardName(model string) string {
	s := strings.NewReplacer("OrangePi", "Orange Pi", "Xunlong ", "", "FriendlyElec ", "", "FriendlyARM ", "", "FriendlyArm ", "", "Zero2W", "Zero 2W", "Zero2 W", "Zero 2W", "Zero3", "Zero 3").Replace(model)
	return strings.Join(strings.Fields(boardNoise.ReplaceAllString(s, "")), " ")
}
