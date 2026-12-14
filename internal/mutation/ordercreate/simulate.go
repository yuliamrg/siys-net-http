package ordercreate

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"
)

// scheduleRow es una franja con su técnico ya resuelto.
type scheduleRow struct {
	ScheduleInput
	technicianID string
	technician   item
}

// parallel ejecuta fn(0..n-1) en paralelo y devuelve el primer error por posición.
func parallel(n int, fn func(i int) error) error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = fn(i)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func get(ctx context.Context, api API, path string) (any, error) {
	var out any
	if err := api.GetJSON(ctx, path, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func needsNameResolution(req Request) bool {
	if req.CustomerName != "" || req.SubsidiaryName != "" || req.OrderTypeName != "" || req.EquipmentNames != nil {
		return true
	}
	for _, row := range req.Schedule {
		if row.TechnicianName != "" {
			return true
		}
	}
	return false
}

// catalogReads son las respuestas crudas de los catálogos; por IDs se leen las cinco a la vez
// y por nombres sede y equipos esperan a que se resuelva el cliente y la sede.
type catalogReads struct {
	customer, subsidiary, orderType, equipment, user any
}

func readCatalogs(ctx context.Context, api API, req Request) (catalogReads, error) {
	var reads catalogReads
	targets := map[string]*any{"/customer": &reads.customer, "/order-type": &reads.orderType, "/user": &reads.user}
	paths := []string{"/customer", "/order-type", "/user"}
	if !needsNameResolution(req) {
		targets["/subsidiary?customer="+encodeURIComponent(req.CustomerID)] = &reads.subsidiary
		targets["/equipment?subsidiary="+encodeURIComponent(req.SubsidiaryID)+"&active=1"] = &reads.equipment
		paths = []string{
			"/customer",
			"/subsidiary?customer=" + encodeURIComponent(req.CustomerID),
			"/order-type",
			"/equipment?subsidiary=" + encodeURIComponent(req.SubsidiaryID) + "&active=1",
			"/user",
		}
	}
	err := parallel(len(paths), func(i int) error {
		value, err := get(ctx, api, paths[i])
		if err != nil {
			return err
		}
		*targets[paths[i]] = value
		return nil
	})
	return reads, err
}

// Simulate valida la solicitud contra los catálogos vivos y la disponibilidad de SIYS y arma
// el payload exacto. Solo hace GET.
func Simulate(ctx context.Context, api API, file, sourceSHA256 string, req Request, now time.Time) (Simulation, error) {
	byName := needsNameResolution(req)
	reads, err := readCatalogs(ctx, api, req)
	if err != nil {
		return Simulation{}, err
	}

	customers, err := list(reads.customer, "clientes")
	if err != nil {
		return Simulation{}, err
	}
	var customer item
	if req.CustomerID != "" {
		customer, err = findEntity(customers, req.CustomerID, "El cliente")
	} else {
		customer, err = findEntityByName(customers, req.CustomerName, "El cliente", []string{"name"}, "", normalizeName)
	}
	if err != nil {
		return Simulation{}, err
	}
	customerID, err := resolvedID(customer, "El cliente")
	if err != nil {
		return Simulation{}, err
	}
	if byName {
		if reads.subsidiary, err = get(ctx, api, "/subsidiary?customer="+encodeURIComponent(customerID)); err != nil {
			return Simulation{}, err
		}
	}

	subsidiaries, err := list(reads.subsidiary, "sedes del cliente")
	if err != nil {
		return Simulation{}, err
	}
	customerContext := fmt.Sprintf(`del cliente "%s" (ID: %s)`, nameOf(customer, customerID), customerID)
	var subsidiary item
	if req.SubsidiaryID != "" {
		subsidiary, err = findEntity(subsidiaries, req.SubsidiaryID, "La sede")
	} else {
		subsidiary, err = findEntityByName(subsidiaries, req.SubsidiaryName, "La sede", []string{"name"}, customerContext, normalizeName)
	}
	if err != nil {
		return Simulation{}, err
	}
	subsidiaryID, err := resolvedID(subsidiary, "La sede")
	if err != nil {
		return Simulation{}, err
	}
	if byName {
		if reads.equipment, err = get(ctx, api, "/equipment?subsidiary="+encodeURIComponent(subsidiaryID)+"&active=1"); err != nil {
			return Simulation{}, err
		}
	}

	types, err := list(reads.orderType, "tipos de orden")
	if err != nil {
		return Simulation{}, err
	}
	var orderType item
	if req.OrderTypeID != "" {
		orderType, err = findEntity(types, req.OrderTypeID, "El tipo de orden")
	} else {
		orderType, err = findEntityByName(types, req.OrderTypeName, "El tipo de orden", []string{"name", "description"}, "", normalizeName)
	}
	if err != nil {
		return Simulation{}, err
	}
	orderTypeID, err := resolvedID(orderType, "El tipo de orden")
	if err != nil {
		return Simulation{}, err
	}

	equipments, equipmentIDs, err := resolveEquipment(reads.equipment, req, subsidiary, subsidiaryID)
	if err != nil {
		return Simulation{}, err
	}

	users, err := list(reads.user, "usuarios")
	if err != nil {
		return Simulation{}, err
	}
	rows, err := resolveTechnicians(users, req.Schedule)
	if err != nil {
		return Simulation{}, err
	}
	technicianIDs, technicians, nameByID, err := technicianSummary(users, rows)
	if err != nil {
		return Simulation{}, err
	}

	availability, dates, err := checkAvailability(ctx, api, rows)
	if err != nil {
		return Simulation{}, err
	}
	blockers := []string{}
	for _, slot := range availability {
		if !slot.Available {
			blockers = append(blockers, fmt.Sprintf("Tecnico %s no disponible entre %s y %s.", slot.TechnicianID, slot.StartLocal, slot.EndLocal))
		}
	}

	resolvedEquipments := make([]Entity, 0, len(equipments))
	for i, equipment := range equipments {
		requested := ""
		if req.EquipmentNames != nil {
			requested = (*req.EquipmentNames)[i]
		}
		resolvedEquipments = append(resolvedEquipments, Entity{ID: equipmentIDs[i], Name: matchingDisplayName(equipment, requested, []string{"name"}, equipmentIDs[i])})
	}
	resolvedTechnicians := make([]Entity, 0, len(technicians))
	for i, technician := range technicians {
		name, ok := nameByID[technicianIDs[i]]
		if !ok {
			name = nameOf(technician, technicianIDs[i])
		}
		resolvedTechnicians = append(resolvedTechnicians, Entity{ID: technicianIDs[i], Name: name})
	}

	absolute, err := filepath.Abs(file)
	if err != nil {
		absolute = file
	}
	return Simulation{
		SchemaVersion: schemaVersion, Kind: "order-create-simulation", DryRun: true, SimulatedAt: formatISO(now),
		Source:  Source{File: absolute, SHA256: sourceSHA256},
		Request: req,
		Resolved: Resolved{
			Customer:    Entity{ID: customerID, Name: matchingDisplayName(customer, req.CustomerName, []string{"name"}, customerID)},
			Subsidiary:  Entity{ID: subsidiaryID, Name: matchingDisplayName(subsidiary, req.SubsidiaryName, []string{"name"}, subsidiaryID)},
			OrderType:   Entity{ID: orderTypeID, Name: matchingDisplayName(orderType, req.OrderTypeName, []string{"name", "description"}, orderTypeID)},
			Equipments:  resolvedEquipments,
			Technicians: resolvedTechnicians,
		},
		Availability: availability,
		Payload: Payload{
			Equipments: equipmentIDs, Type: orderTypeID, Customer: customerID, Subsidiary: subsidiaryID,
			Material: req.Material, Observations: req.Observations, Users: technicianIDs, Dates: dates,
		},
		Validation: Validation{Ready: len(blockers) == 0, Blockers: blockers},
		Safety:     Safety{SiysWritesAttempted: 0, CatalogAndAvailabilityMethod: "GET", OrderEndpointCalled: false},
	}, nil
}

func resolveEquipment(raw any, req Request, subsidiary item, subsidiaryID string) ([]item, []string, error) {
	catalog, err := list(raw, "equipos activos de la sede")
	if err != nil {
		return nil, nil, err
	}
	scope := fmt.Sprintf(`de la sede "%s" (ID: %s)`, nameOf(subsidiary, subsidiaryID), subsidiaryID)
	var selectors []string
	if req.EquipmentIDs != nil {
		selectors = *req.EquipmentIDs
	} else if req.EquipmentNames != nil {
		selectors = *req.EquipmentNames
	}
	equipments := make([]item, 0, len(selectors))
	ids := make([]string, 0, len(selectors))
	for _, selector := range selectors {
		var equipment item
		if req.EquipmentIDs != nil {
			equipment, err = findEntity(catalog, selector, "El equipo activo")
		} else {
			equipment, err = findEntityByName(catalog, selector, "El equipo activo", []string{"name"}, scope, normalizeEquipmentName)
		}
		if err != nil {
			return nil, nil, err
		}
		equipments = append(equipments, equipment)
	}
	for _, equipment := range equipments {
		id, err := resolvedID(equipment, "El equipo activo")
		if err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
	}
	return equipments, ids, nil
}

func resolveTechnicians(users []item, schedule []ScheduleInput) ([]scheduleRow, error) {
	var onlyTechnicians []item
	for _, user := range users {
		if technical, ok := user["itIsTechnical"].(bool); ok && technical {
			onlyTechnicians = append(onlyTechnicians, user)
		}
	}
	rows := make([]scheduleRow, 0, len(schedule))
	for _, row := range schedule {
		var technician item
		var err error
		if row.TechnicianID != "" {
			technician, err = findEntity(users, row.TechnicianID, "El tecnico")
		} else {
			technician, err = findEntityByName(onlyTechnicians, row.TechnicianName, "El tecnico", []string{"name"}, "entre usuarios marcados como tecnicos", normalizeName)
		}
		if err != nil {
			return nil, err
		}
		if technical, _ := technician["itIsTechnical"].(bool); !technical {
			identifier := row.TechnicianID
			if identifier == "" {
				identifier = row.TechnicianName
			}
			return nil, usagef("El usuario %s existe, pero no esta marcado como tecnico.", identifier)
		}
		id, err := resolvedID(technician, "El tecnico")
		if err != nil {
			return nil, err
		}
		rows = append(rows, scheduleRow{ScheduleInput: row, technicianID: id, technician: technician})
	}
	return rows, rejectResolvedOverlaps(rows)
}

// rejectResolvedOverlaps repite la comprobación de solapes con los técnicos ya resueltos: un
// ID y un nombre pueden apuntar al mismo técnico.
func rejectResolvedOverlaps(rows []scheduleRow) error {
	for left := range rows {
		a := rows[left]
		aStart, _ := parseLocal(a.StartLocal, "")
		aEnd, _ := parseLocal(a.EndLocal, "")
		for right := left + 1; right < len(rows); right++ {
			b := rows[right]
			if a.technicianID != b.technicianID {
				continue
			}
			bStart, _ := parseLocal(b.StartLocal, "")
			bEnd, _ := parseLocal(b.EndLocal, "")
			if aStart.UTC.Before(bEnd.UTC) && bStart.UTC.Before(aEnd.UTC) {
				return usagef("schedule[%d] y schedule[%d] se solapan para el mismo tecnico resuelto (%s).", left, right, a.technicianID)
			}
		}
	}
	return nil
}

// technicianSummary devuelve los técnicos únicos en orden de aparición, su entrada de
// catálogo y el nombre a mostrar (el último que se resolvió para cada ID, como el Map de TS).
func technicianSummary(users []item, rows []scheduleRow) ([]string, []item, map[string]string, error) {
	var ids []string
	seen := map[string]bool{}
	nameByID := map[string]string{}
	for _, row := range rows {
		if !seen[row.technicianID] {
			seen[row.technicianID] = true
			ids = append(ids, row.technicianID)
		}
		nameByID[row.technicianID] = matchingDisplayName(row.technician, row.TechnicianName, []string{"name"}, row.technicianID)
	}
	technicians := make([]item, 0, len(ids))
	for _, id := range ids {
		technician, err := findEntity(users, id, "El tecnico")
		if err != nil {
			return nil, nil, nil, err
		}
		technicians = append(technicians, technician)
	}
	return ids, technicians, nameByID, nil
}

func checkAvailability(ctx context.Context, api API, rows []scheduleRow) ([]Availability, []DatePayload, error) {
	availability := make([]Availability, len(rows))
	dates := make([]DatePayload, len(rows))
	err := parallel(len(rows), func(i int) error {
		row := rows[i]
		start, err := parseLocal(row.StartLocal, "startLocal")
		if err != nil {
			return err
		}
		end, err := parseLocal(row.EndLocal, "endLocal")
		if err != nil {
			return err
		}
		query := "order=undefined&start=" + encodeURIComponent(start.Offset()) + "&end=" + encodeURIComponent(end.Offset())
		raw, err := get(ctx, api, "/user/"+encodeURIComponent(row.technicianID)+"/itAvailable?"+query)
		if err != nil {
			return err
		}
		result, ok := raw.(item)
		if !ok {
			return usagef("disponibilidad debe ser un objeto JSON.")
		}
		available, ok := result["available"].(bool)
		if !ok {
			return usagef("La disponibilidad del tecnico %s no contiene available booleano.", row.technicianID)
		}
		availability[i] = Availability{TechnicianID: row.technicianID, StartLocal: row.StartLocal, EndLocal: row.EndLocal, StartUTC: start.ISO(), EndUTC: end.ISO(), Available: available}
		dates[i] = DatePayload{Start: start.ISO(), End: end.ISO(), User: row.technicianID}
		return nil
	})
	return availability, dates, err
}
