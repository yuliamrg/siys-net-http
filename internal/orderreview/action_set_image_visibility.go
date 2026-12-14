package orderreview

// setImageVisibility muestra u oculta una imagen de una actividad: el contrato 1.1 solo
// autoriza el endpoint toggle-hidden (paso `toggle`), que se usa únicamente cuando el estado
// vivo difiere del deseado.
func init() { Register(visibility{name: "setImageVisibility", image: true}) }
