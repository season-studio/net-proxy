package alog

import (
	"fmt"
	"io"
)

var levelStrMap = map[string]int{
	"debug": lvlDebug,
	"info":  lvlInfo,
	"warn":  lvlWarn,
	"error": lvlError,
	"panic": lvlPanic,
	"fatal": lvlFatal,
}

func SetLevel(level string) {
	if lv, ok := levelStrMap[level]; ok {
		setLevel(lv)
	}
}

func Info(str ...any) {
	if checkLevel(lvlInfo) {
		logger.Info(fmt.Sprint(str...))
	}
}

func Infof(format string, args ...any) {
	if checkLevel(lvlInfo) {
		logger.Info(fmt.Sprintf(format, args...))
	}
}

func Debug(str ...any) {
	if checkLevel(lvlDebug) {
		logger.Debug(fmt.Sprint(str...))
	}
}

func Debugf(format string, args ...any) {
	if checkLevel(lvlDebug) {
		logger.Debug(fmt.Sprintf(format, args...))
	}
}

func Warn(str ...any) {
	if checkLevel(lvlWarn) {
		logger.Warn(fmt.Sprint(str...))
	}
}

func Warnf(format string, args ...any) {
	if checkLevel(lvlWarn) {
		logger.Warn(fmt.Sprintf(format, args...))
	}
}

func Error(str ...any) {
	if checkLevel(lvlError) {
		logger.Error(fmt.Sprint(str...))
	}
}

func Errorf(format string, args ...any) {
	if checkLevel(lvlError) {
		logger.Error(fmt.Sprintf(format, args...))
	}
}

func Fatal(str ...any) {
	if checkLevel(lvlFatal) {
		logger.Fatal(fmt.Sprint(str...))
	}
}

func Fatalf(format string, args ...any) {
	if checkLevel(lvlFatal) {
		logger.Fatal(fmt.Sprintf(format, args...))
	}
}

func Panic(str ...any) {
	if checkLevel(lvlPanic) {
		logger.Panic(fmt.Sprint(str...))
	}
}

func Panicf(format string, args ...any) {
	if checkLevel(lvlPanic) {
		logger.Panic(fmt.Sprintf(format, args...))
	}
}

func Sync() {
	syncLog(logger)
}

func SetOutput(writers ...io.Writer) {
	setupLogger(writers...)
}
