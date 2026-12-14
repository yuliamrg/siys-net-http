package orderreview

// validateBatch replica las reglas de lote de parseReview(), en el mismo orden: cuántas veces
// puede aparecer cada transición de estado de la orden y cuáles deben ir solas o al final.
// Son política del lote completo, no de una acción, y se evalúan por nombre aunque la acción
// todavía no esté registrada (las pruebas las ejercen directamente).
func validateBatch(items []WorkItem) error {
	byAction := func(name string) []WorkItem {
		var out []WorkItem
		for _, item := range items {
			if a, ok := item.(*ReviewAction); ok && a.Action == name {
				out = append(out, item)
			}
		}
		return out
	}
	finalize, closing, start := byAction("finalizeOrder"), byAction("closeOrder"), byAction("startOrder")
	last := func() WorkItem {
		if len(items) == 0 {
			return nil
		}
		return items[len(items)-1]
	}
	switch {
	case len(finalize) > 1:
		return plain("Un lote solo puede contener un finalizeOrder.")
	case len(closing) > 1:
		return plain("Un lote solo puede contener un closeOrder.")
	case len(finalize) > 0 && len(closing) > 0:
		return plain("closeOrder y finalizeOrder no pueden coexistir en el mismo lote: finalización y cierre exigen lotes y aprobaciones separados.")
	case len(finalize) == 1 && last() != finalize[0]:
		return plain("finalizeOrder debe ser la última mutación efectiva del lote.")
	case len(closing) == 1 && last() != closing[0]:
		return plain("closeOrder debe ser la última mutación efectiva del lote: el cierre no admite escrituras posteriores.")
	case len(start) > 1:
		return plain("Un lote solo puede contener un startOrder.")
	case len(start) > 0 && len(finalize) > 0:
		return plain("startOrder y finalizeOrder deben aplicarse en lotes separados: la planificación lee el estado vivo antes de escribir.")
	case len(closing) == 1 && len(items) > 1:
		return plain("closeOrder debe ser la única operación del lote: el cierre administrativo exige un lote y una aprobación separados de la mejora.")
	case len(items) == 0:
		return plain("El borrador no contiene cambios ni operaciones.")
	}
	return nil
}
