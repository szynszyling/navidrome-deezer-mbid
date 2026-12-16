//go:build wasip1

package main

import pdk "github.com/extism/go-pdk"

func pluginLog(message string) { pdk.Log(pdk.LogInfo, message) }
