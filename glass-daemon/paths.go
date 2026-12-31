package main

import "github.com/Abhisheksinha1506/committime/config"

func SystemTimeglassPath() (string, error) {
	return config.SystemTimeglassPath()
}

func SystemTimeglassPathCreateIfNotExist() (string, error) {
	return config.SystemTimeglassPathCreateIfNotExist()
}
