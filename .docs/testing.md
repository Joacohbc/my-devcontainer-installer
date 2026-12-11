# Estrategia y Patrones de Pruebas

Este documento detalla la filosofía de pruebas, las técnicas de simulación de infraestructura y las pruebas de regresión de invariantes en `devcontainer-cli`.

---

## 1. Filosofía y Estructura de Pruebas

- **Herramienta Estándar**: Se utiliza exclusivamente el paquete `testing` de la biblioteca estándar de Go. Quedan prohibidos los frameworks de aserción de terceros.
- **Pruebas Basadas en Tablas (*Table-Driven Tests*)**: Estructura recomendada para validar combinaciones de entradas, opciones y casos de error.
- **Obligatoriedad de Cobertura**: Ningún cambio o adición a módulos Dockerfile (`internal/domain/modules/dockerfile`), servicios Compose (`internal/domain/modules/compose`), funciones de generador/resolución (`internal/domain`) o métodos de servicio (`internal/service`) puede fusionarse sin pruebas unitarias que cubran la funcionalidad y sus casos límite.
- **Banderas de Generación**: Un cambio en cómo una bandera de generación modifica la configuración (`applyGenFlags`, `validateConfig`) requiere una prueba que verifique la configuración final tras esas etapas, no solo el valor intermedio; por ejemplo, `TestModeImageResolvesTheImageDefinition` detectó que `--image` sobrescribía la definición ya resuelta.
- **Formularios `huh` en Modo Accesible**: Para probar un campo de `cli/ui` sin terminal se ejecuta el formulario con `WithAccessible(true)`. La entrada debe entregarse una línea por cada lectura (ver `lineReader` en `cli/ui/stepper_test.go`); con un `strings.Reader` la primera pregunta consume toda la entrada y la segunda se bloquea.
- **Navegación del Asistente sin Terminal**: `Stepper.run` recibe un `stepRunner` inyectado que, por cada `screen` (campo, posición, total, secciones y filas de la revisión), devuelve un valor y un resultado (`outcomeNext`, `outcomeBack`, `outcomeEdit`, `outcomeCancel`); así se prueban el recuento de pasos, la vuelta atrás y el ciclo revisión → edición → revisión. Para probar una pantalla, `stepModel` se conduce con `send`, que entrega un mensaje y los que producen sus comandos como lo haría el programa, y `runCmd`, que descarta los comandos que bloquean (temporizadores, parpadeo); la vista se compara sin códigos ANSI (`viewText`).

---

## 2. Simulación de Docker e Infraestructura

Las pruebas nunca deben requerir un daemon de Docker real en ejecución. Toda interacción se intercepta en memoria mediante mocks dedicados.

### Sustitución de Runner en Capa de Servicio
```go
func TestDownService(t *testing.T) {
    fake := &fakeRunner{}
    docker.SetRunner(fake)
    defer docker.ResetRunner()
    docker.ResetDockerCache()

    svc := service.LifecycleService{
        Report: nopReporter{},
    }
    err := svc.Down("/fake/compose.yml", "test-ws", true)
    if err != nil {
        t.Fatalf("unexpected error: %v", err)
    }
}
```

### Ayudantes Compartidos de Prueba (`internal/service/helpers_test.go`)
- `nopReporter`: Implementación silenciosa de `service.Reporter` para pruebas que no validan mensajes de salida.
- `fakeRunner`: Simula respuestas y códigos de salida de llamadas a `exec.Command` hacia Docker.
- `scriptedPrompter`: Entrega respuestas pregrabadas a las consultas del asistente interactivo sin requerir intervención de usuario.
- `buildxRunner` (`builder_test.go`): responde a `docker buildx <verbo>` y `docker context` con respuestas configurables para probar la creación, el retorno al builder `default` y la poda del builder propio.
- `useFakeDocker(t)`: Configura el entorno temporal y restablece automáticamente el runner de Docker al finalizar el test.

### Pruebas de Dominio con `domain.CaptureFunc`
Las funciones puras de dominio reciben clausuras simuladas para capturar salidas de comandos sin importar paquetes de infraestructura:

```go
fakeCapture := func(args []string) (int, string, string) {
    return 0, "172.25.0.0/28\n172.25.0.16/28", ""
}
subnets, err := domain.ListUsedSubnets(fakeCapture)
```

---

## 3. Pruebas de Invariantes y Contratos Críticos

El repositorio contiene una serie de pruebas automatizadas diseñadas específicamente para evitar regresiones arquitectónicas sutiles:

| Nombre de la Prueba | Archivo de Prueba | Invariante que Protege |
|---|---|---|
| `TestEntrypointStageOrder` | `assets_test.go` | Verifica el orden exacto de las funciones de etapa en `entrypoint.sh` y asegura que ninguna llamada invoque funciones inexistentes. |
| `TestSharedVolumesCatalogueIsDeclaredOnlyInGo` | `sharedvolume_test.go` | Valida que el catálogo de volúmenes compartidos se declare únicamente en Go (`ModuleSpec.SharedVolume` / `catalog.AllSharedVolumes()`) y no exista duplicación en scripts de shell. |
| `TestErrorMessagesDoNotPointAtTheWizard` | `recovery_hints_test.go` | Analiza el código fuente de comandos y servicios para garantizar que ninguna sugerencia de error recomiende ejecutar el comando raíz interactivo. |
| `TestEntrypointDoesNotTouchAgentMemoryFiles` | `assets_test.go` | Comprueba que el script de entrypoint jamás escriba directamente en archivos de memoria de agentes (`~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`). |
| `TestAptInstallsSkipRecommends` | `render_test.go` | Inspecciona todos los comandos `apt-get install` generados por los módulos para asegurar la inclusión de `--no-install-recommends`. |
| `TestBuiltinProfileRemoteFlagMatchesPublishedVariants` | `profiles_test.go` | Mantiene sincronizada la propiedad `Remote: true` de los perfiles con la matriz de publicación en CI (`types.RemoteVariants`). |
| `TestRemoteVariantsAreBuiltByCI` | `profiles_test.go` | Exige que cada variante de `types.RemoteVariants` la construya el workflow: las matrices `build-single`/`build-combo`, o el job `build-base-cache` (con `devcontainer-base:latest`) para `base`. |
| `TestLayersOnlyImportDownward` | `cli/internal/layering_test.go` | Verifica las reglas de importación entre capas de `domain`, `infra` y `service` (D35). |
| `TestAgentGroup_DoesNotReplaceTheHumanCommands` | `agent_test.go` | Garantiza que la fachada de agentes mantenga disponibles todos los comandos equivalentes para usuarios humanos. |
| `TestEntrypointScriptEnvExportsTheContract` | `assets_test.go` | Ejecuta `script_env` real y comprueba que `DC_WORKSPACE_DIR`, `DC_WORKSPACE` y `DC_SCRIPT_PHASE` lleguen exportados a los scripts `start` y `service` a pesar de `su -` (D25). |
| `TestSkillExampleProfilesAreValid` / `TestSkillExampleImagesAreValid` | `skill_examples_test.go` | Carga los ejemplos de `skills/devcontainer-cli/examples/` con los cargadores reales de la CLI y exige módulos válidos, scripts sin advertencias de `LintCustomScript`, sintaxis bash correcta y un ejemplo por cada `when`. |
| `TestDocumentedInvocationsExist` | `doc_commands_test.go` | Extrae cada `devcontainer-cli …` de los bloques y fragmentos de código de `skills/`, `.docs/`, `README.md`, `AGENTS.md` y de los textos `Example`/`Long` de Cobra, y exige que la ruta de subcomandos exista y que cada bandera `--larga` sea aceptada por ese comando. |
| `TestDocumentedSpansNameRealCommands` | `doc_spans_test.go` | Revisa los fragmentos `código` de la prosa que empiezan con un grupo de comandos (`image update`, `access ssh --setup`) sin el prefijo `devcontainer-cli`, que la prueba anterior no ve. Los comandos retirados que el registro de decisiones nombra a propósito se listan en `retiredCommands`. |
| `TestRuntimeHintsNameRealCommands` | `doc_commands_test.go` | Analiza con `go/ast` los literales pasados a `fmt.Errorf` y a los métodos de consola/reporter en `cli/commands` y `service`, más la ayuda de cada bandera, y exige que todo comando citado entre comillas simples sea una ruta completa y válida desde la raíz (`'access ssh --setup'`, no `'ssh --setup'`). Única excepción: `'ssh %s'`, el cliente OpenSSH. |
| `TestRuntimeHintsAreRunnable` | `hint_runnable_test.go` | Sobre los avisos en tiempo de ejecución (literales y constantes de paquete pasados a `fmt.Errorf`, `fmt.Sprintf` y a los métodos de consola/reporter; no la ayuda de banderas ni los `Long`), exige que cada `'devcontainer-cli …'` sea ejecutable tal cual: pasa los argumentos posicionales obligatorios (valida contra `cmd.Args`; `<name>` y `%s` cuentan como argumento) y, para los comandos de `promptGuards`, incluye la bandera que evita la pregunta: `--yes` en `system clean`, `container destroy` y `workspace destroy`; `--no-interactive` en `container run` y `workspace init`; `--no-interactive` o `--ports` en `access ssh`; `--no-interactive` o `--pre-release` en `system upgrade`. Un comando nuevo que pregunta se agrega a `promptGuards`. |
| `TestWorkflowInvocationsExist` | `workflow_invocations_test.go` | Revisa cada `devcontainer-cli` que ejecutan los workflows de `.github/workflows/` (une las líneas continuadas con `\`) contra el árbol real: ruta y banderas. `docker-image.yml` solo corre en `main`, así que sin esta prueba un comando movido rompe la CI después del merge con todos los checks del PR en verde. |
| `TestTopLevelDomains` / `TestCommandVerbs_CanonicalOnly` | `command_tree_test.go` | Fija los 10 dominios de primer nivel más `agent` y exige los verbos canónicos `list` y `remove` (nunca `ls`, `rm` ni `unset`) en todo el árbol (D40). |
| `TestConfigHoldsOnlySettings` / `TestSystemGroupsMaintenance` | `command_tree_test.go` | `config` contiene solo parámetros globales y `system` agrupa `clean`, `builder` y `upgrade` (D40). |
| `TestContainerLifecycleRequiresTarget` / `TestWorkspaceLifecycleCommandsExist` | `command_tree_test.go` | `container start`, `stop` y `restart` exigen un contenedor; el stack del proyecto se opera con `workspace start`, `stop` y `restart` (D40). |
| `TestEveryWizardStepExplainsItself` / `TestReviewStepClosesOnlyTheInitWizard` | `service/wizard_presentation_test.go` | Cada paso de `workspace init`, en varias ramas de respuestas, declara `Section` y `Description`, las opciones de los pasos que orientan la configuración explican su efecto, y el asistente termina en la revisión, que solo agrega `Configure` (D41). |
| `TestSelectableEntriesHaveDescription` | `catalog/description_test.go` | Todo módulo Dockerfile y servicio Compose seleccionable declara `Description` (D41). |
| `TestStepModelShowsEveryChoiceOfAShortList` | `cli/ui/stepper_test.go` | Una lista corta del asistente muestra todas sus opciones a pesar del recorte de filas de `MultiSelect` en huh v2 (D41). |
| `TestStepperEditAsksAgainAStepWhoseStartingValueChanged` / `TestStepperEscOnTheEditedStepUndoesTheEdit` | `cli/ui/stepper_test.go` | Tras editar desde la revisión, se vuelve a preguntar un paso cuyo valor inicial cambió aunque sus opciones no, y esc en el paso editado restaura las respuestas previas y vuelve a la revisión (D41). |
| `TestStepModelCountsChoicesOutOfView` / `TestShortListHasNoScrollMarks` | `cli/ui/stepper_test.go` | Una lista de más de 10 opciones indica cuántas quedan arriba y abajo de la vista; una lista corta no muestra esas marcas (D41). |
| `TestAskLoneMapsLeavingToErrCancelled` / `TestLonePromptEchoesTheAnswer` | `cli/ui/prompt_test.go` | `askLone` recibe el ejecutor de pantalla inyectado (sin TTY) y convierte cualquier salida que no sea una respuesta en `ui.ErrCancelled`; un prompt suelto respondido deja su línea de eco y uno cancelado no deja nada (D41). |
| `TestLoneLongSelectFiltersAndEscClearsTheFilter` / `TestWizardLongSelectDoesNotFilter` / `TestLoneFilterableListDropsColourCodes` | `cli/ui/prompt_test.go` | Solo un `Select` suelto largo filtra: mientras se filtra oculta las marcas de desplazamiento, esc limpia el filtro y vuelve al inicio de la lista, el asistente nunca filtra y las etiquetas filtrables pierden sus códigos de color (D41). |
| `TestProfileWizardStepsExplainThemselvesAndEndOnTheReview` / `TestProfileWizardRefusesABadOrTakenID` / `TestParseProfileScripts` / `TestProfileWizardDraft` | `service/profile_wizard_test.go` | `profile create` es un asistente con revisión: cada paso tiene sección y ayuda, el id se rechaza por formato o si ya existe, los scripts `ruta[:when]` deben poder leerse y no compartir nombre de archivo, y las respuestas forman el perfil (etiqueta vacía → `Custom Profile <id>`). |
| `TestConfirmFieldUsesTheFieldWhenThePrompterCan` | `service/profile_wizard_test.go` | `confirmField` entrega el campo completo a un prompter con `FieldPrompter` y cae en `Confirm` con el título si no lo tiene. |
| `TestReduceKeepsEverySharedVolumeTheStepOffered` | `service/wizard_presentation_test.go` | `reduce` conserva todo volumen compartido que el paso ofreció, porque filtra contra el mismo borrador terminado (D41). |
| `TestInitRejectsForcePromptWithNoInteractive` | `commands/answer_flags_test.go` | `workspace init` rechaza `--force-prompt` junto con `--no-interactive` en lugar de abrir el asistente. |
| `TestPrintHelpersStripColourOffTerminal` | `cli/ui/output_test.go` | Los ayudantes de impresión de `ui` eliminan los colores cuando la salida no es un terminal, ya que lipgloss v2 no lo hace en `Render`. |
| `TestRootWithoutSubcommandPrintsHelp` / `TestRootRejectsGenerateFlags` / `TestRootLongNamesRealSubcommands` | `command_tree_test.go` | La raíz solo muestra ayuda, rechaza las banderas de generación y su `Long` nombra subcomandos reales (D40). |
