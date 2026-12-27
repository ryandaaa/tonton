package main

import "tonton/internal/app"

// buildVersion is injected by the Debian prerelease packaging script.
var buildVersion = "development"

func main() { app.Run(buildVersion) }
