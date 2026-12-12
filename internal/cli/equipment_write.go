package cli

import (
	"github.com/spf13/cobra"

	"github.com/yuliamrg/siys-net-http/internal/application"
	"github.com/yuliamrg/siys-net-http/internal/mutation"
	actions "github.com/yuliamrg/siys-net-http/internal/mutation/actions/equipment"
	"github.com/yuliamrg/siys-net-http/internal/presentation"
)

// writeFlags son las banderas comunes de todo comando de escritura.
type writeFlags struct {
	confirm     bool
	asJSON      bool
	auditOutput string
}

func (f *writeFlags) bind(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.confirm, "confirm", false, "Escribe en SIYS. Sin esta bandera solo simula e imprime el plan.")
	cmd.Flags().BoolVar(&f.asJSON, "json", false, "Imprime el resultado como JSON.")
	cmd.Flags().StringVar(&f.auditOutput, "audit-output", "", "Ruta del JSON de auditoría (por defecto, %LOCALAPPDATA%\\SIYS\\audit\\).")
}

func (f *writeFlags) options() application.WriteOptions {
	return application.WriteOptions{Confirm: f.confirm, AuditOutput: f.auditOutput}
}

// equipmentWriter arma el escritor con el cliente de SIYS del runtime.
func equipmentWriter(cmd *cobra.Command) (application.EquipmentWriter, error) {
	rt, err := runtimeFor(cmd)
	if err != nil {
		return application.EquipmentWriter{}, err
	}
	return rt.Writer()
}

// writeRun conecta un caso de uso de escritura con la salida: imprime el resultado (aunque la
// operación haya fallado) y devuelve el error que fija el código de salida.
func writeRun(cmd *cobra.Command, f *writeFlags, run func(application.EquipmentWriter) (mutation.Result, error)) error {
	writer, err := equipmentWriter(cmd)
	if err != nil {
		return err
	}
	res, err := run(writer)
	if res.Operation != "" {
		if f.asJSON {
			if jsonErr := presentation.JSON(cmd.OutOrStdout(), res); jsonErr != nil && err == nil {
				return jsonErr
			}
		} else {
			presentation.MutationResult(cmd.OutOrStdout(), res)
		}
	}
	return err
}

func newEquipmentWriteCmds() []*cobra.Command {
	return []*cobra.Command{
		newEquipmentCreateCmd(), newEquipmentUpdateCmd(), newEquipmentMoveCmd(),
		newEquipmentRetireCmd(), newEquipmentRestoreCmd(), newEquipmentDeleteCmd(),
		newEquipmentPhotoCmd(), newEquipmentFileCmd(), newEquipmentImportCmd(),
		newEquipmentRefrigerantCmd(),
	}
}

func newEquipmentCreateCmd() *cobra.Command {
	var f writeFlags
	var subsidiary string
	cmd := &cobra.Command{
		Use:   "create <archivo.json> --subsidiary <id>",
		Short: "Crea equipos desde un archivo JSON (idempotente por nombre; simula salvo --confirm).",
		Long: "Crea las fichas del archivo (un objeto o un arreglo) en la sede indicada. type, sub_type y\n" +
			"refrigerant pueden ser _id o nombre y se resuelven contra los catálogos vivos. Un equipo\n" +
			"con el mismo nombre en la sede no se vuelve a crear (alreadyExists).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Create(cmd.Context(), args[0], subsidiary, f.options())
			})
		},
	}
	f.bind(cmd)
	cmd.Flags().StringVar(&subsidiary, "subsidiary", "", "ID de la sede donde se crean los equipos.")
	return cmd
}

func newEquipmentUpdateCmd() *cobra.Command {
	var f writeFlags
	cmd := &cobra.Command{
		Use:   "update <archivo.json>",
		Short: "Actualiza campos de equipos con un PUT completo (muestra el diff; simula salvo --confirm).",
		Long: "El archivo es un arreglo de {\"_id\": \"...\", \"set\": {campo: valor}}. Cada equipo se relee en\n" +
			"vivo, se arma el PUT con todos sus campos editables y solo cambian los de set. La verificación\n" +
			"exige que cada campo de set quede como se pidió y que ningún otro campo editable cambie.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Update(cmd.Context(), args[0], f.options())
			})
		},
	}
	f.bind(cmd)
	return cmd
}

func newEquipmentMoveCmd() *cobra.Command {
	var f writeFlags
	var location string
	cmd := &cobra.Command{
		Use:   "move <id> --location <id>",
		Short: "Cambia la locación de un equipo dentro de su sede (simula salvo --confirm; sin validar en producción).",
		Long: "Cambia la locación de un equipo dentro de su sede con PUT equipment/set-location.\n\n" +
			"Hacer a un equipo hijo de otro (equipo padre) no está soportado: SIYS lo rechazó en producción " +
			"(CastError en father, 2026-12-11) y la web tampoco lo permite. Mover entre locaciones aún no se " +
			"validó en producción porque las sedes de prueba no tienen locaciones.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Move(cmd.Context(), args[0], location, "", f.options())
			})
		},
	}
	f.bind(cmd)
	cmd.Flags().StringVar(&location, "location", "", "ID de la locación destino (dentro de la sede).")
	_ = cmd.MarkFlagRequired("location")
	return cmd
}

func newEquipmentRetireCmd() *cobra.Command {
	var f writeFlags
	cmd := &cobra.Command{
		Use:   "retire <id>",
		Short: "Da de baja un equipo (state 4; reversible con restore). Simula salvo --confirm.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Retire(cmd.Context(), args[0], f.options())
			})
		},
	}
	f.bind(cmd)
	return cmd
}

func newEquipmentRestoreCmd() *cobra.Command {
	var f writeFlags
	cmd := &cobra.Command{
		Use:   "restore <id>",
		Short: "Reactiva un equipo dado de baja. Simula salvo --confirm.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Restore(cmd.Context(), args[0], f.options())
			})
		},
	}
	f.bind(cmd)
	return cmd
}

func newEquipmentDeleteCmd() *cobra.Command {
	var f writeFlags
	var flags actions.DeleteFlags
	cmd := &cobra.Command{
		Use:   "delete <id> --confirm --i-understand-delete",
		Short: "Borra un equipo (probablemente irreversible; prefiere retire).",
		Long: "Borrar exige --confirm y --i-understand-delete; si el equipo tiene mantenimientos, también\n" +
			"--force-with-history. Sin ellas solo simula y explica por qué no escribe. Dar de baja\n" +
			"(retire) es reversible; borrar no.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Delete(cmd.Context(), args[0], flags, f.options())
			})
		},
	}
	f.bind(cmd)
	cmd.Flags().BoolVar(&flags.Understand, "i-understand-delete", false, "Confirma que borrar no es lo mismo que dar de baja.")
	cmd.Flags().BoolVar(&flags.ForceWithHistory, "force-with-history", false, "Permite borrar un equipo que tiene mantenimientos.")
	return cmd
}

func newEquipmentPhotoCmd() *cobra.Command {
	group := &cobra.Command{Use: "photo", Short: "Agrega o quita fotos de un equipo."}
	var add, remove writeFlags
	addCmd := &cobra.Command{
		Use:   "add <id> <imagen>",
		Short: "Sube una foto (jpg, jpeg, png o gif, máx. 15 MB). Simula salvo --confirm.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &add, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.PhotoAdd(cmd.Context(), args[0], args[1], add.options())
			})
		},
	}
	add.bind(addCmd)
	removeCmd := &cobra.Command{
		Use:   "remove <id> <photoId>",
		Short: "Borra una foto del equipo. Simula salvo --confirm.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &remove, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.PhotoRemove(cmd.Context(), args[0], args[1], remove.options())
			})
		},
	}
	remove.bind(removeCmd)
	group.AddCommand(addCmd, removeCmd)
	return group
}

func newEquipmentFileCmd() *cobra.Command {
	group := &cobra.Command{Use: "file", Short: "Agrega o quita archivos de un equipo."}
	var add, remove writeFlags
	addCmd := &cobra.Command{
		Use:   "add <id> <archivo>",
		Short: "Sube un archivo (máx. 15 MB). Simula salvo --confirm.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &add, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.FileAdd(cmd.Context(), args[0], args[1], add.options())
			})
		},
	}
	add.bind(addCmd)
	removeCmd := &cobra.Command{
		Use:   "remove <id> <fileId>",
		Short: "Borra un archivo del equipo. Simula salvo --confirm.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &remove, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.FileRemove(cmd.Context(), args[0], args[1], remove.options())
			})
		},
	}
	remove.bind(removeCmd)
	group.AddCommand(addCmd, removeCmd)
	return group
}

func newEquipmentImportCmd() *cobra.Command {
	var f writeFlags
	var subsidiary string
	cmd := &cobra.Command{
		Use:   "import <archivo.json> --subsidiary <id>",
		Short: "Importa equipos nuevos en una sola llamada (omite los que ya existen). Simula salvo --confirm.",
		Long: "Mismas fichas y resoluciones que create, restringidas a las 16 columnas de la importación\n" +
			"masiva de SIYS. Se envía un único POST equipment/import y se verifica releyendo la sede.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.Import(cmd.Context(), args[0], subsidiary, f.options())
			})
		},
	}
	f.bind(cmd)
	cmd.Flags().StringVar(&subsidiary, "subsidiary", "", "ID de la sede donde se importan los equipos.")
	return cmd
}

func newEquipmentRefrigerantCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "refrigerant",
		Short: "Administra el catálogo de refrigerantes de SIYS.",
	}
	var f writeFlags
	add := &cobra.Command{
		Use:   "add <nombre>",
		Short: "Agrega un refrigerante al catálogo (no duplica equivalentes). Simula salvo --confirm.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeRun(cmd, &f, func(w application.EquipmentWriter) (mutation.Result, error) {
				return w.AddRefrigerant(cmd.Context(), args[0], f.options())
			})
		},
	}
	f.bind(add)
	cmd.AddCommand(add)
	return cmd
}
