// Package version expone la versión del binario, fijada en el build con -ldflags.
package version

// Version, Commit y Date se sobrescriben con -ldflags "-X ...".
var (
	Version = "dev"
	Commit  = "local"
	Date    = "unknown"
)
