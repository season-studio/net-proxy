package alog

import (
	"io"
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

var logger *zap.Logger
var atomLevel = zap.NewAtomicLevel()

const (
	lvlDebug = 0
	lvlInfo  = 1
	lvlWarn  = 2
	lvlError = 3
	lvlPanic = 4
	lvlFatal = 5
)

var levelMap = map[int]zapcore.Level{
	lvlDebug: zapcore.DebugLevel,
	lvlInfo:  zapcore.InfoLevel,
	lvlWarn:  zapcore.WarnLevel,
	lvlError: zapcore.ErrorLevel,
	lvlPanic: zapcore.PanicLevel,
	lvlFatal: zapcore.FatalLevel,
}

func setLevel(level int) {
	if lv, ok := levelMap[level]; ok {
		atomLevel.SetLevel(lv)
	} else {
		atomLevel.SetLevel(zapcore.InfoLevel)
	}
}

func checkLevel(level int) bool {
	if lv, ok := levelMap[level]; ok {
		return atomLevel.Enabled(lv)
	}
	return false
}

func syncLog(log *zap.Logger) {
	if log != nil {
		log.Sync()
	}
}

func setupLogger(writers ...io.Writer) {
	// 定义 ConsoleEncoder 配置
	encoderCfg := zapcore.EncoderConfig{
		TimeKey:        "T",
		LevelKey:       "L",
		NameKey:        "N",
		CallerKey:      "C",
		MessageKey:     "M",
		StacktraceKey:  "S",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.CapitalColorLevelEncoder, // 带颜色的级别
		EncodeTime:     zapcore.ISO8601TimeEncoder,       // 时间格式
		EncodeDuration: zapcore.StringDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	// 使用 ConsoleEncoder 而不是 JSONEncoder
	consoleEncoder := zapcore.NewConsoleEncoder(encoderCfg)

	// 创建核心
	cores := make([]zapcore.Core, len(writers))
	for i, w := range writers {
		cores[i] = zapcore.NewCore(consoleEncoder, zapcore.AddSync(w), atomLevel)
	}
	core := zapcore.NewTee(cores...)

	// 创建日志
	syncLog(logger)
	logger = zap.New(core)
}

func init() {
	setupLogger(os.Stdout)
}
