package application

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yuliamrg/siys-net-http/internal/appdir"
	"github.com/yuliamrg/siys-net-http/internal/basemaster"
	"github.com/yuliamrg/siys-net-http/internal/basesync"
	"github.com/yuliamrg/siys-net-http/internal/catalog"
	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
	"github.com/yuliamrg/siys-net-http/internal/siysapi"
)

// syncModules son los módulos que base sync publica, en orden de escritura.
var syncModules = []catalog.Module{catalog.Clients, catalog.Sites, catalog.Users, catalog.Equipment, catalog.Orders, catalog.Quotes}

// factTable es la tabla propia de cada módulo; las demás que escribe son dependencias.
var factTable = map[catalog.Module]string{
	catalog.Clients: "siys_dm_clientes", catalog.Sites: "siys_dm_sedes", catalog.Users: "siys_dm_usuarios",
	catalog.Equipment: "siys_fact_equipos", catalog.Orders: "siys_fact_ordenes", catalog.Quotes: "siys_fact_cotizaciones",
}

// BaseSyncInput son las opciones de siys base sync.
type BaseSyncInput struct {
	Database   string
	Contract   string
	Modules    []catalog.Module // vacío: todos
	Subsidiary []string         // nil: todas las sedes maestras con siys_id
	Start, End string
	MaxPages   int
	DryRun     bool
}

// BaseSyncSites resume el alcance por sedes maestras.
type BaseSyncSites struct {
	Requested int      `json:"solicitadas"`
	Pending   []string `json:"pendientes"`
	Absent    []string `json:"ausentes"`
}

// BaseSyncModule es el resultado de un módulo.
type BaseSyncModule struct {
	Module       string         `json:"module"`
	Status       string         `json:"status"`
	Read         int            `json:"registros_leidos"`
	Written      int            `json:"registros_escritos"`
	Dependencies map[string]int `json:"dependencias"`
	UpdatesState bool           `json:"actualiza_frescura"`
	OutsideScope int            `json:"descartados_fuera_alcance"`
	Duplicates   int            `json:"duplicados"`
	Pages        int            `json:"paginas"`
	Warnings     []string       `json:"advertencias"`
	Error        string         `json:"error,omitempty"`

	failure error
	batch   basesync.Batch
	// relate completa las relaciones que dependen de lo que ya existe en la réplica.
	relate func(knownEquipment map[string]bool)
}

// BaseSyncResult es la salida de siys base sync.
type BaseSyncResult struct {
	Command    string           `json:"command"`
	Contract   string           `json:"contract"`
	Database   string           `json:"database"`
	DryRun     bool             `json:"dry_run"`
	Status     string           `json:"status"`
	CutID      string           `json:"cut_id"`
	Scope      string           `json:"scope"`
	Sites      BaseSyncSites    `json:"coverage"`
	Modules    []BaseSyncModule `json:"modules"`
	DurationMS int64            `json:"duration_ms"`
}

// OpenBaseSource prepara la lectura de SIYS para Base: sin caché local, ni como fuente ni
// como archivo de lecturas (contrato de escritura, cli_cache_archive=false).
func (r *Runtime) OpenBaseSource(noAutoLogin bool) (*Catalog, error) {
	api, err := r.API()
	if err != nil {
		return nil, err
	}
	api.Archive = nil
	api.NoAutoLogin = noAutoLogin
	return &Catalog{API: api, Now: time.Now, Pause: betweenBatches, loadPath: appdir.EndpointsPath(r.ConfigDir)}, nil
}

// DefaultContractPath resuelve el contrato del checkout de Base configurado.
func DefaultContractPath() string {
	if root := os.Getenv("BASE_OPERATIVA_PROJECT_ROOT"); root != "" {
		return filepath.Join(root, "schema", "siys-write-contract.json")
	}
	return ""
}

// BaseSync lee SIYS para las sedes maestras y publica cada módulo completo en la SQLite
// indicada. Devuelve el resumen aunque un módulo falle; el error es el del primer fallo.
func (c *Catalog) BaseSync(ctx context.Context, input BaseSyncInput) (*BaseSyncResult, error) {
	started := c.now()
	modules := orderedSyncModules(input.Modules)
	var period *basesync.Period
	if slices.Contains(modules, catalog.Orders) || slices.Contains(modules, catalog.Quotes) {
		if _, _, _, err := selectionParams(catalog.Orders, input.Start, input.End); err != nil {
			return nil, err
		}
		period = &basesync.Period{Start: input.Start, End: input.End}
	}
	contract, err := basesync.LoadContract(input.Contract)
	if err != nil {
		return nil, err
	}
	scope, err := basemaster.ReadScope(ctx, input.Database, input.Subsidiary)
	if err != nil {
		return nil, clierr.New(clierr.Usage, "invalid_scope", err.Error()+".")
	}
	if err := checkDestination(ctx, contract, input.Database); err != nil {
		return nil, err
	}

	run := &baseSync{
		source: c, input: input, scope: scope, period: period, reads: map[catalog.Module]Fetched{},
		projector: &basesync.Projector{Contract: contract, ObservedAt: started.UTC().Format("2006-01-02T15:04:05Z")},
	}
	result := &BaseSyncResult{
		Command: "base sync", Contract: contract.Version, Database: scope.DatabasePath, DryRun: input.DryRun,
		CutID: rand.Text(), Scope: scope.Modalidad,
		Sites: BaseSyncSites{Requested: len(scope.SiysIDs), Pending: []string{}, Absent: []string{}},
	}
	for _, pending := range scope.Pending {
		result.Sites.Pending = append(result.Sites.Pending, pending.Nombre)
	}

	// Todas las lecturas HTTP terminan antes de abrir el destino para escribir.
	items, err := run.readAll(ctx, modules)
	if err != nil {
		return nil, err
	}
	result.Sites.Absent = append(result.Sites.Absent, run.absent...)
	if input.DryRun {
		err = run.preview(ctx, modules, items)
	} else {
		err = run.publish(ctx, contract, modules, items, result)
	}
	if err != nil {
		return nil, err
	}

	var first error
	result.Status = "ok"
	for _, module := range modules {
		item := items[module]
		item.Status = "ok"
		if item.failure != nil {
			item.Status, item.Error, result.Status = "error", item.failure.Error(), "error"
			if category := categoryOf(item.failure); category == clierr.Incomplete || category == clierr.Safety {
				item.Status = "rechazado"
			}
			if first == nil {
				first = item.failure
			}
		}
		if item.Warnings == nil {
			item.Warnings = []string{}
		}
		result.Modules = append(result.Modules, *item)
	}
	result.DurationMS = c.now().Sub(started).Milliseconds()
	return result, first
}

func categoryOf(err error) clierr.Category {
	var typed *clierr.Error
	if errors.As(err, &typed) {
		return typed.Category
	}
	return clierr.Internal
}

func orderedSyncModules(requested []catalog.Module) []catalog.Module {
	if len(requested) == 0 {
		return syncModules
	}
	var modules []catalog.Module
	for _, module := range syncModules {
		if slices.Contains(requested, module) {
			modules = append(modules, module)
		}
	}
	return modules
}

func checkDestination(ctx context.Context, contract *basesync.Contract, database string) error {
	connection, err := basemaster.OpenReadOnly(database)
	if err != nil {
		return clierr.New(clierr.Usage, "invalid_destination", err.Error()+".")
	}
	defer connection.Close()
	return basesync.CheckDestination(ctx, contract, connection)
}

func incomplete(format string, args ...any) error {
	return clierr.New(clierr.Incomplete, "incomplete_coverage", fmt.Sprintf(format, args...)+" No se escribio el modulo.")
}

// baseSync es una ejecución: el alcance y las lecturas que comparten sus módulos.
type baseSync struct {
	source    *Catalog
	input     BaseSyncInput
	scope     basemaster.Scope
	projector *basesync.Projector
	period    *basesync.Period
	reads     map[catalog.Module]Fetched
	sites     map[string]*jsvalue.Value // sedes del alcance por ID; nil si no se han leído
	customers map[string]string         // sede → cliente por el que se recorrió
	absent    []string
	orders    []*jsvalue.Value
}

func (s *baseSync) readAll(ctx context.Context, modules []catalog.Module) (map[catalog.Module]*BaseSyncModule, error) {
	items := map[catalog.Module]*BaseSyncModule{}
	readers := []struct {
		module catalog.Module
		read   func(context.Context, *BaseSyncModule) error
	}{
		{catalog.Clients, s.readClients}, {catalog.Sites, s.readSites}, {catalog.Equipment, s.readEquipment},
		{catalog.Orders, s.readOrders}, {catalog.Users, s.readUsers}, {catalog.Quotes, s.readQuotes},
	}
	var rejected error // sin sesión válida no se insiste con los demás módulos
	for _, reader := range readers {
		if !slices.Contains(modules, reader.module) {
			continue
		}
		item := &BaseSyncModule{Module: string(reader.module), Dependencies: map[string]int{}, batch: basesync.Batch{Rows: map[string][]basesync.Row{}, Replace: map[string][]string{}}}
		if item.failure = rejected; rejected == nil {
			item.failure = reader.read(ctx, item)
		}
		if ctx.Err() != nil {
			return nil, clierr.New(clierr.Cancelled, "cancelled", "Operación cancelada por el usuario.")
		}
		switch categoryOf(item.failure) {
		case clierr.Cancelled:
			return nil, item.failure
		case clierr.Auth:
			rejected = item.failure
		}
		item.Warnings = append(item.Warnings, s.projector.TakeWarnings()...)
		items[reader.module] = item
	}
	return items, nil
}

func (s *baseSync) maxPages() int {
	if s.input.MaxPages > 0 {
		return s.input.MaxPages
	}
	return 100
}

func (s *baseSync) endpoint(module catalog.Module) (catalog.Endpoint, error) {
	endpoint, found, err := s.source.selectionEndpoint(module)
	if err == nil && !found {
		err = usageError("No hay endpoint definido para " + string(module) + ".")
	}
	return endpoint, err
}

// catalogRows lee una sola vez un catálogo sin filtros (clientes o usuarios), por ID.
func (s *baseSync) catalogRows(ctx context.Context, module catalog.Module, item *BaseSyncModule) (map[string]*jsvalue.Value, error) {
	fetched, ok := s.reads[module]
	if !ok {
		endpoint, err := s.endpoint(module)
		if err != nil {
			return nil, err
		}
		if fetched, err = s.source.fetchEndpoint(ctx, endpoint, catalog.Params{}, s.maxPages()); err != nil {
			return nil, err
		}
		s.reads[module] = fetched
		item.Pages += fetched.PagesFetched
	}
	if fetched.Truncated {
		return nil, incomplete("La lectura de %s quedo truncada.", module)
	}
	rows := make(map[string]*jsvalue.Value, len(fetched.Rows))
	for _, row := range fetched.Rows {
		if id := nativeIdentity(row); id != "" {
			rows[id] = row
		}
	}
	return rows, nil
}

func (s *baseSync) add(item *BaseSyncModule, table string, source basesync.Source) error {
	row, err := s.projector.Project(table, source)
	if err != nil {
		return err
	}
	item.batch.Rows[table] = append(item.batch.Rows[table], row)
	return nil
}

// loadSites recorre SIYS por los clientes maestros y conserva solo las sedes del alcance.
func (s *baseSync) loadSites(ctx context.Context, item *BaseSyncModule) error {
	if s.sites == nil {
		customers, err := basemaster.Customers(ctx, s.input.Database, s.scope.SiysIDs)
		if err != nil {
			return clierr.New(clierr.Usage, "invalid_scope", err.Error()+".")
		}
		endpoint, err := s.endpoint(catalog.Sites)
		if err != nil {
			return err
		}
		sites, owners := map[string]*jsvalue.Value{}, map[string]string{}
		for _, customer := range customers {
			fetched, err := s.source.fetchEndpoint(ctx, endpoint, catalogParam("customer", customer), s.maxPages())
			if err != nil {
				return err
			}
			if fetched.Truncated {
				return incomplete("La lectura de sedes quedo truncada.")
			}
			item.Pages += fetched.PagesFetched
			for _, row := range fetched.Rows {
				id := nativeIdentity(row)
				if !slices.Contains(s.scope.SiysIDs, id) {
					continue
				}
				if owner := basesync.NativeID(row.Get("customer")); owner != "" {
					owners[id] = owner
				} else {
					owners[id] = customer
				}
				sites[id] = row
			}
		}
		s.sites, s.customers = sites, owners
		for _, id := range s.scope.SiysIDs {
			if sites[id] == nil {
				s.absent = append(s.absent, id)
			}
		}
	}
	if len(s.absent) > 0 {
		return incomplete("SIYS no devolvio %d sede(s) maestra(s): %s.", len(s.absent), strings.Join(s.absent, ", "))
	}
	return nil
}

// addClients agrega los clientes de las sedes del alcance.
func (s *baseSync) addClients(ctx context.Context, item *BaseSyncModule) (int, error) {
	clients, err := s.catalogRows(ctx, catalog.Clients, item)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for _, site := range s.scope.SiysIDs {
		id := s.customers[site]
		if seen[id] {
			continue
		}
		seen[id] = true
		client, ok := clients[id]
		if !ok {
			return 0, incomplete("SIYS no devolvio el cliente %s de una sede maestra.", id)
		}
		if err := s.add(item, "siys_dm_clientes", basesync.Source{Record: client}); err != nil {
			return 0, err
		}
	}
	return len(seen), nil
}

func (s *baseSync) readClients(ctx context.Context, item *BaseSyncModule) error {
	if err := s.loadSites(ctx, item); err != nil {
		return err
	}
	var err error
	item.Read, err = s.addClients(ctx, item)
	return err
}

func (s *baseSync) readSites(ctx context.Context, item *BaseSyncModule) error {
	if err := s.loadSites(ctx, item); err != nil {
		return err
	}
	if _, err := s.addClients(ctx, item); err != nil {
		return err
	}
	for _, id := range s.scope.SiysIDs {
		source := basesync.Source{
			Record: s.sites[id], Context: map[string]*jsvalue.Value{"_customerId": jsvalue.NewString(s.customers[id])},
		}
		if err := s.add(item, "siys_dm_sedes", source); err != nil {
			return err
		}
	}
	item.Read = len(s.sites)
	return nil
}

func (s *baseSync) selectRows(ctx context.Context, module catalog.Module, item *BaseSyncModule) ([]*jsvalue.Value, error) {
	selection, err := s.source.SelectSites(ctx, module, SelectionRequest{
		Database: s.input.Database, Subsidiary: s.input.Subsidiary, Start: s.input.Start, End: s.input.End, MaxPages: s.input.MaxPages,
	})
	if err != nil {
		return nil, err
	}
	item.Pages += selection.PagesFetched
	item.Duplicates = selection.Duplicates
	item.OutsideScope = selection.DiscardedOutsideScope
	item.Warnings = append(item.Warnings, selection.Warnings...)
	item.Read = len(selection.Rows)
	if !selection.RequestComplete {
		return nil, incomplete("La lectura de %s no cubrio todas las sedes pedidas.", module)
	}
	return selection.Rows, nil
}

func (s *baseSync) readEquipment(ctx context.Context, item *BaseSyncModule) error {
	rows, err := s.selectRows(ctx, catalog.Equipment, item)
	if err != nil {
		return err
	}
	dimensions := []struct {
		table, key string
		seen       map[string]string
	}{
		{"siys_dm_tipos_equipo", "type", map[string]string{}},
		{"siys_dm_subtipos_equipo", "sub_type", map[string]string{}},
	}
	for _, row := range rows {
		for _, dimension := range dimensions {
			value := row.Get(dimension.key)
			id := basesync.NativeID(value)
			if id == "" {
				continue // sin tipo no se crea catálogo; el equipo se conserva
			}
			canonical := jsvalue.Canonical(value)
			if previous, repeated := dimension.seen[id]; repeated {
				if previous != canonical {
					return clierr.Newf(clierr.Safety, "catalog_conflict", "SIYS devolvio valores distintos para %s %s; no se escribe el modulo.", dimension.key, id)
				}
				continue
			}
			dimension.seen[id] = canonical
			if err := s.add(item, dimension.table, basesync.Source{Record: row, Detail: value}); err != nil {
				return err
			}
		}
		if err := s.add(item, "siys_fact_equipos", basesync.Source{Record: row}); err != nil {
			return err
		}
	}
	return nil
}

// relatedIDs son los _id distintos de un arreglo relacionado de la orden, en orden estable.
func relatedIDs(order *jsvalue.Value, key string) []string {
	var ids []string
	if list := order.Get(key); list != nil && list.Kind == jsvalue.Array {
		for _, entry := range list.Arr {
			if id := basesync.NativeID(entry); id != "" {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// orderUsers son los usuarios que cita una orden: creador, modificador y técnicos.
func orderUsers(order *jsvalue.Value) []string {
	ids := relatedIDs(order, "users")
	for _, key := range []string{"created_by", "modified_by"} {
		if id := basesync.NativeID(order.Get(key)); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *baseSync) readOrders(ctx context.Context, item *BaseSyncModule) error {
	rows, err := s.selectRows(ctx, catalog.Orders, item)
	if err != nil {
		return err
	}
	users, err := s.catalogRows(ctx, catalog.Users, item)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, order := range rows {
		if err := s.add(item, "siys_fact_ordenes", basesync.Source{Record: order}); err != nil {
			return err
		}
		id := nativeIdentity(order)
		for _, table := range []string{"siys_rel_orden_equipos", "siys_rel_orden_tecnicos"} {
			item.batch.Replace[table] = append(item.batch.Replace[table], id)
		}
		for _, user := range orderUsers(order) {
			if record, ok := users[user]; ok && !seen[user] {
				seen[user] = true
				if err := s.add(item, "siys_dm_usuarios", basesync.Source{Record: record}); err != nil {
					return err
				}
			}
		}
		for _, technician := range relatedIDs(order, "users") {
			if users[technician] == nil {
				s.projector.Warn("siys_rel_orden_tecnicos: tecnico ausente en el catalogo de SIYS")
				continue
			}
			s.relation(item, "siys_rel_orden_tecnicos", id, "siys_usuario_id", technician)
		}
	}
	s.orders = rows
	item.relate = func(knownEquipment map[string]bool) {
		for _, order := range rows {
			for _, equipment := range relatedIDs(order, "equipments") {
				if !knownEquipment[equipment] {
					s.projector.Warn("siys_rel_orden_equipos: equipo fuera de la replica")
					continue
				}
				s.relation(item, "siys_rel_orden_equipos", nativeIdentity(order), "siys_equipo_id", equipment)
			}
		}
		item.Warnings = append(item.Warnings, s.projector.TakeWarnings()...)
	}
	return nil
}

func (s *baseSync) relation(item *BaseSyncModule, table, order, column, target string) {
	item.batch.Rows[table] = append(item.batch.Rows[table],
		basesync.Row{"siys_orden_id": order, column: target, "observado_en": s.projector.ObservedAt})
}

func (s *baseSync) readUsers(ctx context.Context, item *BaseSyncModule) error {
	users, err := s.catalogRows(ctx, catalog.Users, item)
	if err != nil {
		return err
	}
	references, err := s.stored(ctx, `SELECT siys_creador_id FROM siys_fact_ordenes UNION SELECT siys_modificador_id FROM siys_fact_ordenes
		WHERE siys_modificador_id IS NOT NULL UNION SELECT siys_usuario_id FROM siys_rel_orden_tecnicos`)
	if err != nil {
		return err
	}
	for _, order := range s.orders {
		references = append(references, orderUsers(order)...)
	}
	slices.Sort(references)
	for _, id := range slices.Compact(references) {
		record, ok := users[id]
		if !ok {
			s.projector.Warn("siys_dm_usuarios: usuario de una orden ausente en el catalogo de SIYS")
			continue
		}
		if err := s.add(item, "siys_dm_usuarios", basesync.Source{Record: record}); err != nil {
			return err
		}
	}
	item.Read = len(item.batch.Rows["siys_dm_usuarios"])
	return nil
}

// readQuotes prepara cada cotización con sus importes y un artículo por fila. Un dato faltante
// deja sin valor esa cotización, con un aviso que la nombra, sin detener a las demás.
func (s *baseSync) readQuotes(ctx context.Context, item *BaseSyncModule) error {
	rows, err := s.selectRows(ctx, catalog.Quotes, item)
	if err != nil {
		return err
	}
	endpoint, err := s.endpoint(catalog.Quotes)
	if err != nil {
		return err
	}
	for _, quote := range rows {
		id := nativeIdentity(quote)
		if !basesync.HasArticles(quote) {
			if quote, err = s.quoteDetail(ctx, endpoint, id); err != nil {
				return err
			}
			item.Pages++
		}
		header, articles, warnings := basesync.PriceQuote(quote)
		for _, warning := range warnings {
			item.Warnings = append(item.Warnings, "Cotizacion "+quoteCode(quote, id)+": "+warning+".")
		}
		if err := s.add(item, "siys_fact_cotizaciones", header); err != nil {
			return err
		}
		item.batch.Replace["siys_fact_cotizacion_items"] = append(item.batch.Replace["siys_fact_cotizacion_items"], id)
		for _, article := range articles {
			if err := s.add(item, "siys_fact_cotizacion_items", article); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *baseSync) quoteDetail(ctx context.Context, endpoint catalog.Endpoint, id string) (*jsvalue.Value, error) {
	detail := catalog.Endpoint{Module: catalog.Quotes, Path: endpoint.Path + "/" + siysapi.EncodeURIComponent(id)}
	fetched, err := s.source.fetchEndpoint(ctx, detail, catalog.Params{}, 1)
	if err != nil {
		return nil, err
	}
	if len(fetched.Rows) != 1 || nativeIdentity(fetched.Rows[0]) != id || nativeSiteID(fetched.Rows[0], catalog.Quotes) == "" {
		return nil, incomplete("SIYS no devolvio el detalle de la cotizacion %s.", id)
	}
	return fetched.Rows[0], nil
}

func quoteCode(quote *jsvalue.Value, id string) string {
	if code := quote.Get("fullCode"); code != nil && code.Kind == jsvalue.String && code.Str != "" {
		return code.Str
	}
	return id
}

// stored lee una columna de identificadores de la réplica actual, en solo lectura.
func (s *baseSync) stored(ctx context.Context, query string) ([]string, error) {
	failed := clierr.New(clierr.IO, "local_io", "No fue posible leer la replica actual.")
	connection, err := basemaster.OpenReadOnly(s.input.Database)
	if err != nil {
		return nil, failed
	}
	defer connection.Close()
	rows, err := connection.QueryContext(ctx, query)
	if err != nil {
		return nil, failed
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, failed
		}
		out = append(out, id)
	}
	if rows.Err() != nil {
		return nil, failed
	}
	return out, nil
}

// preview calcula lo que se escribiría, sin abrir el destino para escribir.
func (s *baseSync) preview(ctx context.Context, modules []catalog.Module, items map[catalog.Module]*BaseSyncModule) error {
	stored, err := s.stored(ctx, "SELECT siys_id FROM siys_fact_equipos")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, id := range stored {
		known[id] = true
	}
	if equipment := items[catalog.Equipment]; equipment != nil && equipment.failure == nil {
		for _, row := range equipment.batch.Rows["siys_fact_equipos"] {
			known[row["siys_id"].(string)] = true
		}
	}
	for _, module := range modules {
		item := items[module]
		if item.failure != nil {
			continue
		}
		if item.relate != nil {
			item.relate(known)
		}
		for table, rows := range item.batch.Rows {
			item.Dependencies[table] = len(rows)
		}
	}
	return nil
}

// publish escribe cada módulo leído en su propia transacción.
func (s *baseSync) publish(ctx context.Context, contract *basesync.Contract, modules []catalog.Module, items map[catalog.Module]*BaseSyncModule, result *BaseSyncResult) error {
	store, err := basesync.Open(ctx, contract, s.input.Database)
	if err != nil {
		return err
	}
	defer store.Close()
	for _, module := range modules {
		item := items[module]
		var period *basesync.Period
		if module == catalog.Orders || module == catalog.Quotes {
			period = s.period
		}
		if !s.scope.Subset {
			if item.UpdatesState, err = store.CoversPrevious(ctx, string(module), period); err != nil {
				return err
			}
			if !item.UpdatesState {
				item.Warnings = append(item.Warnings, "El periodo no cubre el del ultimo corte completo: se publican las filas sin cambiar la frescura del modulo.")
			}
		}
		if item.failure == nil {
			item.failure = s.write(ctx, store, module, period, item, result)
		}
		if item.failure != nil && item.UpdatesState {
			if err := store.RecordFailure(ctx, string(module), item.failure.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *baseSync) write(ctx context.Context, store *basesync.Store, module catalog.Module, period *basesync.Period, item *BaseSyncModule, result *BaseSyncResult) error {
	if item.relate != nil {
		known, err := store.Existing(ctx, "siys_fact_equipos")
		if err != nil {
			return err
		}
		item.relate(known)
	}
	var state *basesync.State
	if item.UpdatesState {
		state = s.state(module, period, item, result)
	}
	written, err := store.Write(ctx, item.batch, state)
	if err != nil {
		return err
	}
	item.Dependencies = written
	item.Written = written[factTable[module]]
	return nil
}

// state describe el corte global completo que queda registrado en sync_fuentes.
func (s *baseSync) state(module catalog.Module, period *basesync.Period, item *BaseSyncModule, result *BaseSyncResult) *basesync.State {
	observed := s.projector.ObservedAt
	return &basesync.State{
		Module: string(module), Observed: observed,
		Filters: map[string]any{"sedes_solicitadas": s.scope.SiysIDs, "periodo": period},
		Coverage: map[string]any{
			"cut_id": result.CutID, "modalidad": s.scope.Modalidad,
			"sedes": map[string]any{
				"solicitadas": len(s.scope.SiysIDs), "resueltas": len(s.scope.SiysIDs) - len(s.absent),
				"pendientes": result.Sites.Pending, "ausentes": result.Sites.Absent,
			},
			"cobertura_solicitud_completa": true,
			"cobertura_global_completa":    true,
			"paginas":                      item.Pages,
			"registros_leidos":             item.Read,
			"registros_escritos":           len(item.batch.Rows[factTable[module]]),
			"descartados_fuera_alcance":    item.OutsideScope,
			"duplicados":                   item.Duplicates,
			"advertencias":                 append([]string{}, item.Warnings...),
			"ultimo_corte_completo":        map[string]string{"cut_id": result.CutID, "observado_en": observed},
		},
	}
}
