package images

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// cdnBase es el CDN donde SIYS guarda las fotos de las actividades.
const cdnBase = "https://siys.sfo3.cdn.digitaloceanspaces.com"

// Evidence es una foto visible de una actividad, ya descargada y con su huella.
type Evidence struct {
	MaintenanceID string
	EquipmentID   string // vacío si el mantenimiento no lo informa
	EquipmentName string
	EquipmentType string
	TaskID        string
	ActivityID    string
	ActivityName  string
	ImageURL      string
	LocalFile     string
	SHA256        string
}

func (e Evidence) value() *jsvalue.Value {
	var equipmentID *jsvalue.Value
	if e.EquipmentID != "" {
		equipmentID = jsvalue.NewString(e.EquipmentID)
	}
	return jsvalue.Build(
		jsvalue.E("maintenanceId", jsvalue.NewString(e.MaintenanceID)),
		jsvalue.E("equipmentId", equipmentID),
		jsvalue.E("equipmentName", jsvalue.NewString(e.EquipmentName)),
		jsvalue.E("equipmentType", jsvalue.NewString(e.EquipmentType)),
		jsvalue.E("taskId", jsvalue.NewString(e.TaskID)),
		jsvalue.E("activityId", jsvalue.NewString(e.ActivityID)),
		jsvalue.E("activityName", jsvalue.NewString(e.ActivityName)),
		jsvalue.E("imageUrl", jsvalue.NewString(e.ImageURL)),
		jsvalue.E("localFile", jsvalue.NewString(e.LocalFile)),
		jsvalue.E("sha256", jsvalue.NewString(e.SHA256)),
	)
}

var unsafeName = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// safeName deja un nombre de archivo de hasta 120 caracteres seguros.
func safeName(value string) string {
	name := unsafeName.ReplaceAllString(value, "_")
	if len(name) > 120 {
		name = name[:120]
	}
	return name
}

// fileURL es la URL pública de un archivo de SIYS, o vacía si falta la ruta o el nombre.
func fileURL(file *jsvalue.Value) string {
	pathPart := strings.Trim(text(file.Get("path")), "/")
	name := strings.TrimLeft(text(file.Get("name")), "/")
	if pathPart == "" || name == "" {
		return ""
	}
	return cdnBase + "/" + pathPart + "/" + name
}

// urlPathname es new URL(url).pathname para una URL del CDN: sin consulta ni fragmento, con
// las barras invertidas como barras y los caracteres no permitidos en porcentaje.
func urlPathname(url string) string {
	rest := strings.TrimPrefix(url, cdnBase)
	if cut := strings.IndexAny(rest, "?#"); cut >= 0 {
		rest = rest[:cut]
	}
	rest = strings.ReplaceAll(rest, `\`, "/")
	var b strings.Builder
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c <= 0x20 || c >= 0x7f || strings.IndexByte(`"<>`+"`{}", c) >= 0 {
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)+0x100, 16)[1:]))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// extname es path.extname: la extensión del último segmento, con punto, o vacía.
func extname(p string) string {
	base := p[strings.LastIndexByte(p, '/')+1:]
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || base == ".." {
		return ""
	}
	return base[dot:]
}

// DefaultOutputs son los archivos por defecto de un snapshot: el manifiesto de evidencia y el
// borrador de revisión, en private/image-analysis/ (relativo al directorio actual).
func DefaultOutputs(snapshotPath string) (analysis, review string) {
	base := filepath.Base(snapshotPath)
	stem := strings.TrimSuffix(base, extname(base))
	dir := filepath.Join("private", "image-analysis")
	return filepath.Join(dir, "analysis-"+stem+".json"), filepath.Join(dir, "review-"+stem+".json")
}

// planEvidence recorre el snapshot y lista las fotos visibles por actividad, en el orden del
// snapshot. Las fotos sin URL o sin identificadores completos se omiten, pero cuentan para el
// índice del nombre local. Aún no están descargadas (sin huella).
func planEvidence(snapshot *jsvalue.Value, cacheDir string) []Evidence {
	var planned []Evidence
	for _, maintenance := range entries(snapshot.Get("maintenances")) {
		detail := rec(maintenance.Get("detail"))
		equipment := rec(detail.Get("equipment"))
		equipmentName := text(equipment.Get("name"))
		if equipmentName == "" {
			equipmentName = "Equipo sin nombre"
		}
		equipmentType := text(rec(equipment.Get("type")).Get("name"))
		for _, task := range entries(detail.Get("tasks")) {
			for _, activity := range entries(task.Get("activitys")) {
				activityID, taskID, maintenanceID := text(activity.Get("_id")), text(task.Get("_id")), text(maintenance.Get("maintenanceId"))
				for index, file := range entries(activity.Get("file")) {
					url := fileURL(file)
					if url == "" || activityID == "" || taskID == "" || maintenanceID == "" {
						continue
					}
					ext := extname(urlPathname(url))
					if ext == "" {
						ext = ".jpg"
					}
					planned = append(planned, Evidence{
						MaintenanceID: maintenanceID, EquipmentID: text(maintenance.Get("equipmentId")),
						EquipmentName: equipmentName, EquipmentType: equipmentType,
						TaskID: taskID, ActivityID: activityID, ActivityName: text(activity.Get("name")),
						ImageURL:  url,
						LocalFile: filepath.Join(cacheDir, safeName(activityID+"-"+strconv.Itoa(index)+ext)),
					})
				}
			}
		}
	}
	return planned
}
