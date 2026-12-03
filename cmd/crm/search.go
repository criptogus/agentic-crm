package main

import "strings"

func contains(s, q string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(q)) }
