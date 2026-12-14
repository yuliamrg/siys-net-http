// Package version expone la versión del binario.
package version

// Version es la versión publicada de la CLI. Los consumidores (siys-order-improver y las skills)
// exigen un semver con versión mínima, así que nunca debe quedar en un valor no numérico.
// Commit y Date los fija scripts/build.ps1 con -ldflags "-X ...".
var (
	Version = "1.0.0"
	Commit  = "local"
	Date    = "unknown"
)
