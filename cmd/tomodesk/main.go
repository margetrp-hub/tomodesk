package main

import (
	"github.com/margetrp-hub/tomodesk/editions/oss"
	"github.com/margetrp-hub/tomodesk/pkg/app"
)

func main() {
	app.Run(oss.Edition())
}
