package config

import (
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
)

func NewLogger(v *viper.Viper) *logrus.Logger {
	log := logrus.New()
	log.SetLevel(logrus.Level(v.GetInt("log.level")))
	log.SetFormatter(&logrus.JSONFormatter{})
	return log
}
