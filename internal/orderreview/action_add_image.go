package orderreview

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/yuliamrg/siys-net-http/internal/clierr"
	"github.com/yuliamrg/siys-net-http/internal/jsvalue"
)

// addImage agrega una imagen a una actividad. Con `source` sube el archivo aprobado
// (`POST /file`, que devuelve el fileId; el SHA-256 aprobado se comprueba antes de cualquier
// lectura) y lo asocia (`PATCH .../add-file/{fileId}`, con los índices de tarea y actividad
// resueltos justo antes de escribir). Con un `fileId` existente solo asocia, sin volver a subir.
// `original.fileIds` protege la lista de imágenes de la actividad.
func init() {
	Register(addImage{actionInfo{name: "addImage", needsMaintenance: true, finalStep: "attach", writes: 1}})
}

type addImage struct{ actionInfo }

var sha256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

var imageExtensions = []string{".jpg", ".jpeg", ".png", ".gif"}

// EstimatedWrites son dos con archivo nuevo (subir y asociar) y una al reutilizar un fileId.
func (addImage) EstimatedWrites(item *ReviewAction) int {
	if item.Source != nil {
		return 2
	}
	return 1
}

// isAbsolutePath replica path.isAbsolute de Node para la plataforma actual.
func isAbsolutePath(p string) bool {
	if p == "" {
		return false
	}
	if runtime.GOOS != "windows" {
		return p[0] == '/'
	}
	if p[0] == '/' || p[0] == '\\' {
		return true
	}
	letter := p[0] | 0x20
	return len(p) > 2 && letter >= 'a' && letter <= 'z' && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}

// extension replica path.extname de Node: el último punto del nombre, salvo que sea el primero.
func extension(p string) string {
	base := filepath.Base(p)
	index := strings.LastIndex(base, ".")
	if index <= 0 || base == ".." {
		return ""
	}
	return base[index:]
}

func (a addImage) Parse(in *ParseInput) (*ReviewAction, error) {
	id := in.OperationID
	if in.TaskID == "" && in.TaskRef == "" {
		return nil, plainf("%s requiere taskId o taskRef.", id)
	}
	if in.ActivityID == "" && in.ActivityRef == "" {
		return nil, plainf("%s requiere activityId o activityRef.", id)
	}
	original, err := record(in.Item.Get("original"), "original de "+id)
	if err != nil {
		return nil, err
	}
	if _, err := parseStringList(original.Get("fileIds"), id+".original.fileIds"); err != nil {
		return nil, err
	}
	var source *Source
	if raw := in.Item.Get("source"); raw != nil {
		fields, err := record(raw, "source de "+id)
		if err != nil {
			return nil, err
		}
		sourcePath := strOrEmpty(fields.Get("path"))
		sha := strings.ToLower(strOrEmpty(fields.Get("sha256")))
		if sourcePath == "" || !isAbsolutePath(sourcePath) || !sha256Pattern.MatchString(sha) {
			return nil, plainf("%s.source requiere path absoluto y sha256.", id)
		}
		if !contains(imageExtensions, strings.ToLower(extension(sourcePath))) {
			return nil, plainf("%s: extensión de imagen no permitida.", id)
		}
		source = &Source{Path: sourcePath, SHA256: sha}
	}
	existing := strOrEmpty(in.Item.Get("fileId"))
	if source == nil && existing == "" {
		return nil, plainf("%s requiere source o fileId existente autorizado.", id)
	}
	action := &ReviewAction{
		OperationIDValue: id, Action: a.name, MaintenanceID: in.BaseMaintenanceID, MaintenanceRef: in.MaintenanceRef,
		TaskID: in.TaskID, TaskRef: in.TaskRef, ActivityID: in.ActivityID, ActivityRef: in.ActivityRef,
		Source: source, Original: original,
	}
	if source == nil {
		action.FileID = existing
	}
	return action, nil
}

func (a addImage) Plan(ctx context.Context, env *Env, plan *Plan, item *ReviewAction) error {
	operationID := item.OperationIDValue
	item.SetWrites(a.EstimatedWrites(item))
	targets := env.Targets(item)
	if targets.Unresolved {
		plan.Pend(item)
		return nil
	}
	maintenanceID, taskID, activityID, err := requireActivityTargets(targets, operationID)
	if err != nil {
		return err
	}
	detail, err := env.LiveDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	located, err := activityCurrent(detail, taskID, activityID)
	if err != nil {
		return err
	}
	if !sameIDs(idsOf(located.Activity.Get("file")), baselineFileIDs(item)) {
		return plainf("Conflicto en %s: cambió la lista de imágenes.", operationID)
	}
	plan.Pend(item)
	return nil
}

func baselineFileIDs(item *ReviewAction) []string {
	list, _ := parseStringList(item.Original.Get("fileIds"), "")
	return list
}

// responseID replica responseId(): el ID de la respuesta de una subida.
func responseID(value *jsvalue.Value) string {
	if value == nil || (value.Kind != jsvalue.Object && value.Kind != jsvalue.Array) {
		return ""
	}
	nested := func(key string) string {
		if child := value.Get(key); child != nil && child.Kind == jsvalue.Object {
			return idOf(child.Get("_id"))
		}
		return ""
	}
	for _, id := range []string{idOf(value.Get("_id")), idOf(value.Get("id")), nested("activity"), nested("file"), nested("data")} {
		if id != "" {
			return id
		}
	}
	return ""
}

func (a addImage) Apply(ctx context.Context, env *Env, item *ReviewAction) error {
	operationID := item.OperationIDValue
	maintenanceID, taskID, activityID, err := requireActivityTargets(env.Targets(item), operationID)
	if err != nil {
		return err
	}
	contract := env.Contract.Actions[a.name]
	attach := contract["attach"]
	base := func(step string) AuditStep {
		return AuditStep{OperationID: operationID, Action: item.Action, Step: step, MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID}
	}
	fileID := item.FileID
	if prior := env.PriorStep(operationID, "upload", StepCompleted); prior != nil && prior.FileID != "" {
		fileID = prior.FileID
	}
	if fileID == "" {
		if fileID, err = a.upload(ctx, env, item, contract["upload"], maintenanceID, taskID, activityID); err != nil {
			return err
		}
	}
	detail, err := env.LoadDetail(ctx, maintenanceID)
	if err != nil {
		return err
	}
	located, err := activityCurrent(detail, taskID, activityID)
	if err != nil {
		return err
	}
	step := base("attach")
	step.FileID, step.TaskIndex, step.ActivityIndex = fileID, &located.TaskIndex, &located.ActivityIndex
	if contains(idsOf(located.Activity.Get("file")), fileID) {
		step.Status = StepAlreadyApplied
		if err := env.Progress(step); err != nil {
			return err
		}
	} else {
		path, err := EndpointFor(attach.Path, map[string]string{
			"maintenanceId": maintenanceID, "taskId": taskID, "activityId": activityID, "fileId": fileID,
			"taskIndex": itoa(located.TaskIndex), "activityIndex": itoa(located.ActivityIndex),
		})
		if err != nil {
			return err
		}
		verify := func() (bool, error) {
			fresh, err := env.LoadDetail(ctx, maintenanceID)
			if err != nil {
				return false, err
			}
			current, err := activityCurrent(fresh, taskID, activityID)
			if err != nil {
				return false, err
			}
			return contains(idsOf(current.Activity.Get("file")), fileID), nil
		}
		step.Status = StepCompleted
		if err := env.SendVerified(ctx, path, attach.Method, nil, attach.Response, verify, step); err != nil {
			return err
		}
	}
	env.Produced[operationID] = ProducedIDs{MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID, FileID: fileID}
	env.MarkApplied(item)
	return nil
}

// upload sube el archivo aprobado y devuelve su fileId. Si el resultado es ambiguo relee el
// mantenimiento (la lectura es parte del contrato de TypeScript) y deja el paso ambiguo; nunca
// reintenta la subida.
func (a addImage) upload(ctx context.Context, env *Env, item *ReviewAction, upload Endpoint, maintenanceID, taskID, activityID string) (string, error) {
	operationID := item.OperationIDValue
	base := AuditStep{OperationID: operationID, Action: item.Action, Step: "upload", MaintenanceID: maintenanceID, TaskID: taskID, ActivityID: activityID}
	content, err := os.ReadFile(item.Source.Path)
	if err != nil {
		return "", clierr.Newf(clierr.IO, "local_io", "%s", nodeFSMessage(err, item.Source.Path))
	}
	folder, miniatura := upload.Folder, upload.Miniatura
	if folder == "" {
		folder = "maintenance-files"
	}
	if miniatura == "" {
		miniatura = "1"
	}
	body := jsvalue.Build(
		jsvalue.E("content", jsvalue.NewString(base64.StdEncoding.EncodeToString(content))),
		jsvalue.E("folder", jsvalue.NewString(folder)),
		jsvalue.E("miniatura", jsvalue.NewString(miniatura)),
		jsvalue.E("fileName", jsvalue.NewString(filepath.Base(item.Source.Path))),
	)
	sent, err := env.Send(ctx, upload.Method, upload.Path, body, upload.Response)
	if err != nil {
		if isAmbiguousWrite(err) {
			if _, readErr := env.LoadDetail(ctx, maintenanceID); readErr != nil {
				return "", readErr
			}
			if perr := env.ambiguous(base, errMessage(err)); perr != nil {
				return "", perr
			}
		}
		return "", err
	}
	fileID := responseID(sent.Value)
	if fileID == "" {
		return "", plainf("La carga de %s no devolvió fileId.", operationID)
	}
	step := base
	step.FileID = fileID
	if err := env.completedStep(ctx, step); err != nil {
		return "", err
	}
	return fileID, nil
}
