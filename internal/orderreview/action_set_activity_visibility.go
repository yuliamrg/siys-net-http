package orderreview

// setActivityVisibility muestra u oculta una actividad completa:
// PUT .../activity/{activityId}?field=visible con cuerpo booleano (paso `update` del contrato 1.1).
func init() { Register(visibility{name: "setActivityVisibility"}) }
