package logging

import (
	"log"
	"os"
)

type Logger struct {
	infoLog  *log.Logger
	errorLog *log.Logger
	file     *os.File
}

func NewLogger(logPath string) (*Logger, error) {
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}

	return &Logger{
		infoLog:  log.New(file, "[INFO] ", log.LstdFlags),
		errorLog: log.New(file, "[ERROR] ", log.LstdFlags),
		file:     file,
	}, nil
}

func (l *Logger) Info(msg string, args ...any) {
	l.infoLog.Printf(msg, args...)
}

func (l *Logger) Error(msg string, args ...any) {
	l.errorLog.Printf(msg, args...)
}

func (l *Logger) Close() error {
	return l.file.Close()
}
