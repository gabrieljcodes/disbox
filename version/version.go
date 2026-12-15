package version

// Version is overridden at build time via -ldflags="-X relais/version.Version=<tag>".
var Version = "dev"
