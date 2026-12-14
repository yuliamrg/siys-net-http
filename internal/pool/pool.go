// Package pool ejecuta tareas con un límite de concurrencia (mapConcurrent y mapPool de
// TypeScript) conservando el orden de los resultados.
package pool

import "sync"

// Map aplica fn a cada elemento con a lo sumo limit tareas simultáneas y devuelve los
// resultados en el orden de entrada. Tras el primer error no se inicia ninguna tarea nueva y
// se devuelve ese error. Un límite menor que 1 equivale a 1.
func Map[T, R any](items []T, limit int, fn func(T) (R, error)) ([]R, error) {
	results := make([]R, len(items))
	if len(items) == 0 {
		return results, nil
	}
	workers := min(max(limit, 1), len(items))
	var (
		mu       sync.Mutex
		next     int
		firstErr error
		wait     sync.WaitGroup
	)
	claim := func() (int, bool) {
		mu.Lock()
		defer mu.Unlock()
		if firstErr != nil || next >= len(items) {
			return 0, false
		}
		index := next
		next++
		return index, true
	}
	for range workers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for {
				index, ok := claim()
				if !ok {
					return
				}
				result, err := fn(items[index])
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = err
				}
				results[index] = result
				mu.Unlock()
			}
		}()
	}
	wait.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, nil
}
