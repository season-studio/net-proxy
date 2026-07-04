package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	flag := ""
	if len(os.Args) > 1 {
		flag = os.Args[1]
	}
	switch flag {
	case "--time-stamp":
		now := time.Now()
		fmt.Printf("%04d%02d%02d%02d%02d%02d%03d\n", now.Year(), now.Month(), now.Day(), int(now.Hour()), int(now.Minute()), int(now.Day()), now.Nanosecond()/1e6)
	}
}
