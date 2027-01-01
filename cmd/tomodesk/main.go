package main

import (
	"github.com/ohlao/tomodesk/editions/oss"
	"github.com/ohlao/tomodesk/pkg/app"
)

func main() {
	app.Run(oss.Edition())
}
