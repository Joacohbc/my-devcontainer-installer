# Arquitectura del Sistema

Este documento describe la arquitectura técnica, las fronteras entre capas, los contratos transversales y las decisiones arquitectónicas fundamentales (`D1..Dn`) de `devcontainer-cli`.

---

## 1. Visión General y Diagrama de Capas

El diseño del proyecto sigue una arquitectura estricta en 4 capas desacopladas por responsabilidad. Una capa solo puede importar las capas inferiores, nunca las superiores. Todo el código interno reside en paquetes bajo `internal/`, impidiendo importaciones externas.

```mermaid
flowchart TD
    CMD["cmd/devcontainer-cli\n(main.go: punto de entrada, señales, versionado)"]
    CLI["internal/cli\n(commands, ui.Console, pick: interacción, flags, prompts)"]
    SVC["internal/service\n(orquestación de negocio, reportes y prompts vía interfaces)"]
    DOM["internal/domain\n(generador, resolver, validadores, catálogo, fingerprint, tipos)"]
    INF["internal/infra\n(docker, git, assets embebidos, sshdefaults, project paths)"]

    CMD --> CLI
    CLI --> SVC
    SVC --> DOM
    SVC --> INF
    DOM -.->|CaptureFunc inyectado| SVC
```

### Tabla de Responsabilidades por Capa

| Capa | Paquete | Propósito y Reglas Estrictas |
|---|---|---|
| **Punto de Entrada** | `cmd/devcontainer-cli` | Enrutamiento de señal SIGINT/SIGTERM (código de salida 130), inyección de versión por ldflags, inicialización del comando raíz y mapeo de errores a códigos de salida. Cero lógica de negocio. |
| **Interacción** | `internal/cli` | Definición de comandos Cobra (`cli/commands`), prompts interactivos (`cli/ui`), selector de contenedores (`cli/pick`). Parsea banderas, conduce prompts y menús, y delega validación, escritura de archivos y trabajo con Docker en `internal/service` (D34). **Tiene prohibido importar `infra/docker`, `infra/git` u `os/exec`.** |
| **Servicio** | `internal/service` | Orquesta los casos de uso coordinando llamadas a `domain` e `infra`. Emite mensajes y solicita entradas únicamente a través de las interfaces `Reporter` y `Prompter`. **Puede importar `domain` e `infra`; tiene prohibido importar `cli`.** Ejecuta Docker mediante `infra/docker`; solo las sesiones interactivas del cliente SSH del anfitrión (`ssh.go`, `portforward.go`) y la autocomprobación del binario (`update_check.go`) usan `os/exec` directamente. |
| **Dominio** | `internal/domain` | Reglas puras de generación de Dockerfile y Compose, resolución de dependencias entre módulos, validaciones, cálculo de huella digital, cálculo de subredes y tipos del sistema. Lee y escribe los archivos de definición propios de la CLI (`devcontainer.config.json`, `images.json`, perfiles, `image.yml`, configuración global), pero nunca ejecuta procesos ni accede a la red. **Tiene prohibido importar `infra`, `service`, `cli`, `os/exec` o `net/http`.** |
| **Infraestructura** | `internal/infra` | Ejecución de procesos Docker (`infra/docker`), comandos Git (`infra/git`), extracción de assets embebidos (`infra/assets`), valores por defecto SSH (`infra/sshdefaults`) y resolución de rutas de proyecto (`infra/project`). **Tiene prohibido importar `domain` o `cli`.** |

---

## 2. Fronteras e Interfaces de Aislamiento

### Inyección de Consultas Docker (`CaptureFunc`)
Las funciones de dominio que necesitan consultar información del daemon de Docker (ej. lista de subredes ocupadas o existencia de imágenes) no importan `infra/docker`. En su lugar, reciben un parámetro funcional:

```go
type CaptureFunc func(args []string) (status int, stdout, stderr string)
```

La capa de servicio provee la clausura que envuelve `docker.DockerCapture`. Esto permite probar cualquier función de dominio sin invocar procesos reales de Docker.

### Interfaces de Entrada y Salida (`service.Reporter` y `service.Prompter`)
Los servicios no imprimen en consola directamente ni leen stdin. Interactúan exclusivamente mediante:
- `Reporter`: `Info`, `Warn`, `Success`, `Error`, `Fatal`, `Debug`.
- `Prompter`: `Ask`, `Confirm`, `Select`, `Multiselect`, y `Wizard(build func(*State) []Step)`.

Cada paso de `Wizard` es un `Step` (`Key` y `Build func(*State) Field`). El `Field` declara el tipo de pantalla (`FieldSelect`, `FieldMultiselect`, `FieldInput`, `FieldConfirm` o `FieldReview`), su sección (`Section`: `Project`, `Modules`, `Module options`, `Container`, `Agent skills`, `Variables`, `Review`), `Title`, una ayuda breve (`Description`), las opciones (`Option` con `Description` propia), el valor inicial, `Validate` y, solo en campos de texto, `Preview func(string) []string`, que describe la respuesta mientras se escribe. El paso de revisión (`FieldReview`) forma parte del contrato de `Wizard`: solo `GenerateService.Configure` lo agrega al final; su respuesta es `ReviewConfirm`, y un prompter sin pantalla de revisión (los fakes) registra su `Initial`, que es ese mismo valor. `GenerateService.OverridingFlags` nombra las banderas dadas junto al asistente, que se vuelven a aplicar tras él; la descripción de la revisión las menciona (D41).

La implementación única de terminal es `ui.Console{}` (`internal/cli/ui`), construida sobre `charm.land/{bubbletea,huh,lipgloss,log}/v2`. lipgloss v2 no reduce los colores al perfil del terminal en `Render`, así que toda salida con estilo se imprime mediante `lipgloss.Fprint*` (ayudantes de `ui` y `ui.Fprintln`), que adapta o elimina los colores fuera de un TTY. Los colores adaptativos consultan el fondo del terminal una sola vez, antes de que arranque cada programa de Bubble Tea (`settleColours`) y nunca desde una `View`, porque la respuesta competiría con el lector de teclas del programa; con `NO_COLOR` no se consulta. En pruebas unitarias, se utilizan fakes como `nopReporter` y `scriptedPrompter`.

---

## 3. Mecanismos Transversales Críticos

### El Entorno del Contenedor se Declara como Datos, no como Texto
`PATH` y las variables de entorno pertenecen al entorno del proceso, no a las configuraciones de la shell. Un módulo declara su entorno mediante `dockerfile.ModuleSpec.ProvidesEnv func(opts) ContainerEnv`.

El generador compila este modelo de datos a múltiples destinos:
1. Directiva `ENV` en el `Dockerfile`: alcanza a todos los procesos sin necesidad de invocar una shell (ej. `devcontainer-cli access shell -- uv pip install x`).
2. Script `~/.dc-env.sh`: exporta variables para shells interactivas y sesiones SSH no interactivas (`.zshenv`).

### Aislamiento de Workspace por Repositorio
Cada repositorio se monta en `/workspaces/<workspace>`. El entrypoint crea un enlace simbólico de conveniencia en `/workspace/<workspace>`. Nunca existe un `/workspace` compartido plano entre múltiples proyectos, lo cual impediría que herramientas de IA mezclen sus historiales de conversación indexados por ruta.

### Arquitectura de Volúmenes Compartidos por Módulo (`devcontainer-vol-<id>`)
Cada módulo Dockerfile puede declarar un volumen reutilizable (`ModuleSpec.SharedVolume`) con categoría `config` o `cache` y sus rutas destino en el directorio personal del contenedor. Los volúmenes se habilitan por *opt-in* explícito (`compose.sharedVolumes` / `--shared-volumes`) y se montan en `/mnt/shared/<id>` como volúmenes `external: true`. Dos mecanismos evitan enlaces rotos al proyectarlos en el home:
1. **Alias con forma de home en la raíz de cada volumen**: enlaces relativos como `.config/gh -> ../gh` creados tanto por `shared-volumes.sh` en el entrypoint como por el asistente de sincronización.
2. **`link_or_keep`**: primitiva en shell que crea directorios padres con propiedad de `devuser`, respeta archivos reales preexistentes y crea enlaces simbólicos sin sobrescribir datos del usuario.

### Builder BuildKit Propio (`devcontainer-cli`)
Toda compilación de imágenes de la CLI pasa por `service.BuilderService`, que la enruta al builder `devcontainer-cli` (driver `docker-container`, creado en el primer uso) mediante `BUILDX_BUILDER` en Compose y `docker buildx build --load --builder devcontainer-cli` en `image build`. Si el builder no puede atender la compilación (host remoto, imagen de partida solo presente en el daemon local, builder inutilizable), esta se ejecuta en el builder `default` de Docker; un fallo en el builder propio se reintenta una vez en `default`. Detalle y límites en D33.

### Contrato de Python y uv
Para garantizar que `uv pip install` funcione limpiamente en el contenedor:
1. `UV_SYSTEM_PYTHON=1`: selecciona el intérprete del contenedor en lugar de forzar un entorno virtual.
2. `UV_BREAK_SYSTEM_PACKAGES=1`: sortea las restricciones de PEP 668 en Ubuntu 24.04.
3. `chown` no recursivo: asigna permisos de escritura a `devuser` sobre las rutas dinámicas provistas por `sysconfig.get_path("purelib")` y `("scripts")`.
4. Queda prohibido declarar `VIRTUAL_ENV` a nivel de imagen para no generar advertencias en proyectos que usan `uv add` o `uv run`.

### Ciclo de Vida del Entrypoint (`entrypoint.sh`)
El entrypoint ejecuta una secuencia determinista de funciones de etapa en una única instancia de shell:
```
stage_users → stage_workspace → stage_identity → stage_shared_volumes
  → stage_user_aliases → stage_context_skill → stage_post_scripts
  → stage_services → exec sshd
```
El orden es estricto: `stage_workspace` determina el UID/GID de devuser; `stage_identity` configura `SC_OWNER` (`DEV_UID:DEV_GID`); `stage_shared_volumes` enlaza los volúmenes compartidos montados bajo `/mnt/shared/<id>` antes de crear alias locales y enlazar habilidades.

---

## 4. Decisiones de Arquitectura (`D1..Dn`)

### D1: Reescribir la CLI en Go sobre Cobra
- **Contexto**: La implementación previa en TypeScript/Node (`cli-ts-legacy/`) requería un runtime pesado de Node.js en el host y complicaba la distribución de binarios ligeros e independientes.
- **Decisión**: Reescribir completamente la CLI en Go 1.26 utilizando `spf13/cobra`.
- **Consecuencias**: Binarios autocontenidos sin dependencias externas en el host, tiempos de ejecución inmediatos y compilación cruzada nativa para Linux y macOS.

### D2: Separación Estricta en 4 Capas con Prohibición de Dependencias Hacia Arriba
- **Contexto**: El acoplamiento entre comandos, lógica de negocio y ejecución de comandos del sistema generaba efectos secundarios y dificultaba las pruebas automatizadas.
- **Decisión**: Prohibir llamadas directas a Docker o comandos del sistema operativo desde la capa `cli/commands`. Toda la lógica reside en `service`, y el acceso a Docker se centraliza en `infra/docker`.
- **Consecuencias**: Cobertura de pruebas completa mediante mocks en memoria (`docker.SetRunner`), sin necesidad de un daemon de Docker real en tests unitarios.

### D3: Prohibición de Interacción Directa con Docker para Agentes de IA
- **Contexto**: Agentes externos ejecutando comandos directos de `docker` o modificando archivos en `.dc_<workspace>/` corrompen los estados gestionados y los mapeos de puertos.
- **Decisión**: Establecer como regla inviolable que los agentes operen a través de los subcomandos de `devcontainer-cli agent`.
- **Consecuencias**: Mantenimiento de los invariantes del workspace, puertos limpios y cierre determinista de contenedores.

### D4: Inyección Funcional de Consultas en Dominio (`CaptureFunc`)
- **Contexto**: La capa de dominio requería inspeccionar recursos existentes en Docker (como subredes utilizadas) sin violar la regla de no importar infraestructura.
- **Decisión**: Pasar clausuras `CaptureFunc` a las funciones de dominio que requieren datos de Docker.
- **Consecuencias**: Capa de dominio verificable con tablas de pruebas sin Docker ni red; el acceso a archivos de definición se prueba con directorios temporales (`XDG_CONFIG_HOME`).

### D5: Declaración de Variables de Entorno como Datos
- **Contexto**: Definir variables de entorno en scripts de shell como `.bashrc` impedía que procesos ejecutados sin shell (`docker exec` directo o runners desatendidos) encontraran binarios instalados por los módulos.
- **Decisión**: Modelar el entorno en estructuras Go (`ProvidesEnv`) y compilarlo simultáneamente en directivas `ENV` de Dockerfile y en `~/.dc-env.sh`.
- **Consecuencias**: Coherencia absoluta de `PATH` y variables en cualquier contexto de ejecución (shell interactiva, SSH, ejecución de comandos aislados).

### D6: Aislamiento de Workspace por Proyecto (`/workspaces/<ws>`)
- **Contexto**: Si todos los proyectos compartieran una ruta idéntica `/workspace`, los agentes de IA que guardan historial de chat asociado al directorio de inicio mezclarían los contextos de distintos repositorios.
- **Decisión**: Montar cada proyecto en `/workspaces/<nombre>` y proveer un enlace simbólico complementario en `/workspace/<nombre>`.
- **Consecuencias**: Separación estricta de historiales de sesión y preservación de memoria contextual limpia en herramientas de IA.

### D7: Volumen Compartido Plano con Proyección de Home (reemplazada por D32)
- **Contexto**: Diferentes herramientas esperan sus configuraciones en distintas ubicaciones del home (`~/.claude`, `~/.config/gh`), pero sincronizarlas en un volumen plano generaba enlaces relativos rotos.
- **Decisión**: Estructurar el volumen con identificadores planos (`claude`, `gh`) y generar alias con forma de home dentro del volumen, utilizando `link_or_keep` para enlazar hacia el home del usuario.
- **Consecuencias**: Persistencia fiable de sesiones de herramientas entre reinicios y recreaciones de contenedores.

### D8: Entrypoint con Etapas Nombradas en Shell
- **Contexto**: Un directorio con scripts sueltos estilo `/etc/entrypoint.d/` dificultaba compartir estado y sincronizar dependencias de inicialización críticas.
- **Decisión**: Implementar el entrypoint como un script único con funciones `stage_*` secuenciales y orden explícito.
- **Consecuencias**: Claridad en la secuencia de arranque, facilidad para probar funciones aisladas en tests unitarios y eliminación de condiciones de carrera en el montaje de permisos.

### D9: Contrato Quirúrgico de Python y `uv`
- **Contexto**: Ubuntu 24.04 bloquea instalaciones globales mediante PEP 668, y el uso de entornos virtuales predeterminados a nivel de imagen genera advertencias continuas al trabajar en proyectos basados en `uv`.
- **Decisión**: Configurar `UV_SYSTEM_PYTHON=1`, `UV_BREAK_SYSTEM_PACKAGES=1` y aplicar `chown` específico a las carpetas devueltas por el intérprete sin forzar un `VIRTUAL_ENV` global.
- **Consecuencias**: Operación natural tanto para comandos de proyecto (`uv add`, `uv run`) como para herramientas globales (`uv tool install`) o librerías de sistema (`uv pip install`).

### D10: Generación Dinámica de `~/CONTEXT.md`
- **Contexto**: Los agentes necesitan orientación sobre el contenido real del contenedor, pero documentos estáticos caen en obsolescencia respecto a los módulos seleccionados.
- **Decisión**: Ensamblar `~/CONTEXT.md` a partir de las secciones declaradas por cada módulo y servicio activo. Desde D20 se escribe en el directorio de construcción para todo modo y se monta como archivo de solo lectura; ya no se hornea en la imagen.
- **Consecuencias**: Documentación exacta, verificable y libre de discrepancias para cada contenedor generado.

### D11: Habilidades de Agente con Alcance de Proyecto
- **Contexto**: Instalar habilidades globales mediante `npx skills add -g` escribía en el volumen compartido, filtrando herramientas de un proyecto a todos los demás contenedores del usuario.
- **Decisión**: Declarar habilidades en `skills.yml` y ejecutarlas dentro del montaje del workspace del proyecto, usando variables de entorno de compose (`DEVCONTAINER_SKILLS`) sin alterar la imagen base.
- **Consecuencias**: Proyectos independientes, reproducibles y sin contaminación cruzada de habilidades.

### D12: Fachada de Agente con Políticas Defensivas Estrictas
- **Contexto**: Ejecutar comandos interactivos o con permisos de root de forma desatendida provoca bloqueos indefinidos o corrupción de permisos en el checkout del host.
- **Decisión**: Crear el grupo `devcontainer-cli agent` con ejecución forzada como `devuser`, prohibición de prompts interactivos y fallos inmediatos ante parámetros faltantes.
- **Consecuencias**: Seguridad operativa absoluta para agentes autónomos.

### D13: Archivo de Configuración SSH Propio, Clave Compartida y Modo Efímero
- **Contexto**: Modificar directamente `~/.ssh/config` o `~/.ssh/known_hosts` del usuario anfitrión genera riesgo de corrupción de configuración, colisiones con conexiones personales y errores `REMOTE HOST IDENTIFICATION HAS CHANGED` cuando se reconstruye la imagen conservando la misma IP privada. Además, las ejecuciones desatendidas (agentes, CI/CD, contenedores efímeros) no deben dejar alias huérfanos en el host.
- **Decisión**:
  1. **Aislamiento de archivos SSH**: Todos los bloques `Host` gestionados (etiquetados con `# devcontainer-cli:managed` y anclados por nombre de contenedor) se escriben en `~/.ssh/devcontainer-cli.config` (configurable vía `config ssh-config-file`), vinculados mediante una única directiva `Include devcontainer-cli.config` al inicio de `~/.ssh/config`. Las claves de host se aíslan en `~/.config/devcontainer-cli/ssh/known_hosts` con `HashKnownHosts no`, re-fijando automáticamente las claves del contenedor en vivo antes de conectar.
  2. **Clave compartida y precedencia**: Se gestiona una clave única `ed25519` (`~/.config/devcontainer-cli/ssh/id_devcontainer`), con precedencia `--key <ruta>` > `defaults.sshKeyPath` (`config ssh-key`) > clave gestionada. La mitad pública se inyecta de forma idempotente (`sort -u` sobre `~/.ssh/authorized_keys` resolviendo el `$HOME` real con `getent passwd` y permisos `700`/`600`); la clave privada nunca entra al contenedor. `config ssh-key --export <user@host>` emite una configuración cliente autocontenida para equipos remotos.
  3. **Salto remoto (`via`)**: Los subcomandos `access ssh via <host> <container>` y `access shell via <host> <container>` (y sus equivalentes en `agent`) alcanzan contenedores en un host Docker remoto. En modo persistente (`--setup` / `--ephemeral=false`) almacenan `ProxyCommand ssh <remote> "nc -q0 $(docker inspect ...) 22"` para resolver la IP privada en el servidor destino y limpiar bloques huérfanos con `config clean ssh` o `workspace destroy`.
  4. **Modo efímero (`--ephemeral`, predeterminado)**: Predeterminado en todos los comandos SSH y port-forward (`access ssh`, `access forward` y `agent forward`). Omite toda lectura/escritura en `~/.ssh/` (`StrictHostKeyChecking=no`, `UserKnownHostsFile=/dev/null`, `LogLevel=ERROR`), asegura igualmente la autorización previa de la clave pública, marca al puerto `22` interno en vivo y utiliza `-J <via>` cuando se especifica salto remoto. Pasar `--ephemeral=false` (o `--setup` en `ssh` / `--alias` en `forward`) cambia al modo persistente en `~/.ssh/devcontainer-cli.config`.
- **Consecuencias**: Aislamiento seguro sin interferir con la configuración SSH personal, reconstrucciones sin falsos positivos de clave modificada y operación limpia para agentes autónomos.

### D14: Capa de Proyecto al Final del Dockerfile (reemplazada por D20)
- **Contexto**: `CONTEXT.md` se copiaba tempranamente en el módulo `aliases`, invalidando la caché de capas de Docker para todos los módulos de lenguaje y herramientas cuando cambiaba el workspace o la configuración de red.
- **Decisión**: Mover la copia de `CONTEXT.md` y cualquier archivo dependiente del contexto a la última capa del Dockerfile, bajo una sección explícita `## PROJECT`.
- **Consecuencias**: Las capas de herramientas son 100% reutilizables entre proyectos que compartan la misma receta. Los builds secundarios locales toman segundos.

### D15: Modo de Compilación `image`
- **Contexto**: Los usuarios requerían utilizar imágenes preexistentes de registros privados o construidas independientemente sin recrear un Dockerfile por proyecto.
- **Decisión**: Introducir el modo `image` (`BuildModeImage`), donde el generador omite la creación del Dockerfile y apunta directamente a la referencia registrada por el módulo `image`.
- **Consecuencias**: Desacoplamiento total entre la preparación de entornos de sistema y el ciclo de vida de los proyectos.

### D16: Aislamiento de Ciclo de Vida para Imágenes Nombradas
- **Contexto**: El comando `destroy` y el limpiador de imágenes huérfanas eliminaban imágenes con el prefijo `devcontainer-cli/` asociadas al proyecto.
- **Decisión**: Asignar a las imágenes creadas por el módulo `image` el prefijo reservado `devcontainer-cli-img/<name>:<tag>`.
- **Consecuencias**: Destruir un proyecto nunca elimina una imagen compartida que otros proyectos puedan estar utilizando.

### D17: Verificación de Compatibilidad por Contrato en Imágenes Externas
- **Contexto**: Descargar imágenes arbitrarias de Docker Hub o GHCR que carecen de `devuser`, OpenSSH o el script de inicialización provoca fallos silenciosos o cuelgues en el arranque.
- **Decisión**: Exigir que toda imagen consumida mediante el modo `image` cumpla el contrato formal inspeccionado vía `CheckImageCompat`: entrypoint en `/entrypoint.sh` y etiqueta `dev.devcontainer-installer.managed="true"`.
- **Consecuencias**: Mensajes de error claros e inmediatos ante imágenes incompatibles antes de intentar levantar el stack de contenedores.

### D18: Consolidación en Dominios Canónicos y Estandarización Estricta de Banderas (Cero Alias)
- **Contexto**: El crecimiento de la CLI acumuló subcomandos dispersos en la raíz, duplicación de comandos entre flujos humanos y de agente, nombres singulares inconsistentes para listas (`--service`, `--skill`, `--with`), banderas booleanas con negaciones asimétricas (`--x` / `--no-x`) y alias heredados que complicaban el mantenimiento, la documentación y el modelo mental de humanos y agentes autónomos.
- **Decisión**:
  1. Estructurar la CLI inicialmente en torno a 6 dominios canónicos de recursos (`workspace`, `access`, `inspect`, `profile`, `image` y `config`), ampliados en D31 con el dominio `container` para separar el ciclo de vida de contenedores individuales de las operaciones de proyecto en `workspace`.
  2. Mantener originalmente la utilidad efímera fuera de `workspace` (movida en D31 a `devcontainer-cli container run`) para levantar contenedores desechables/temporales a partir de imágenes preconstruidas sin archivos de proyecto ni `devcontainer.json`.
  3. Mantener la fachada `agent` exclusivamente para operaciones con semántica y valores predeterminados desatendidos (`exec`, `ssh`, `forward`, `create`, `run`, `destroy`, `cli-info`; `list` se retiró en D36), prohibiendo clones 1:1 de comandos humanos y eliminando alias retrocompatibles innecesarios.
  4. Estandarizar banderas plurales separadas por comas (`--services`, `--skills`, `--modules`, `--ports`, `--volumes`, `--forward-ports`), prohibiendo formas singulares redundantes.
  5. Eliminar banderas tri-state, unificando la negación booleana bajo `--x` / `--x=false` (reservando `--no-interactive`, `--no-tty` y `--no-up` como excepciones canónicas).
- **Consecuencias**: Reducción drástica de superficie de comandos, contratos predecibles y consistentes para scripts y agentes, y eliminación total de ambigüedad en el autocompletado y documentación técnica.

### D19: Repositorio de Configuración Único y Perfiles como Directorios
- **Contexto**: Los perfiles de usuario podían guardarse como archivo plano `<id>.yml` o como directorio, y existía un directorio heredado `presets/`. No había historial de cambios ni una forma simple de reutilizar perfiles, imágenes y habilidades en otra máquina.
- **Decisión**:
  1. Todo perfil de usuario es un directorio `~/.config/devcontainer-cli/profiles/<id>/` con `profile.yml` y sus dependencias (scripts) al lado. Los archivos planos y `presets/` dejan de leerse; `profile list` advierte su presencia y el error de perfil desconocido indica cómo moverlos.
  2. El directorio de configuración global (`domain.GlobalConfigDir()`) es un único repositorio git (`service.ConfigRepo`) que versiona juntos `profiles/`, `images/` y `skills/`.
  3. El `.gitignore` gestionado es una lista de permitidos: solo `.gitignore`, `profiles/`, `images/` y `skills/` se versionan. `config.json`, `images.json`, `router_state.json` y `ssh/` (claves privadas) nunca entran al repositorio.
  4. Cada operación de la CLI que modifica una definición (`profile create|copy|remove`, `image create|remove`, `config skill add|remove`) registra un único commit Conventional limitado a sus rutas (`git add -A -- <ruta>` y `git commit -- <ruta>`), de modo que los cambios manuales ajenos no se mezclan. Nunca se hace `push`.
  5. Si el usuario no tiene identidad git configurada se usa una identidad de respaldo solo para ese commit; si la tiene, se respeta.
  6. Si el directorio de configuración está dentro de otro repositorio (por ejemplo, `~/.config` versionado), se crea un repositorio propio anidado y el externo no recibe commits.
  7. Un fallo de git es siempre una advertencia: la definición ya se escribió y la operación se considera exitosa.
  8. `UserImageDir()` deriva de `GlobalConfigDir()` (y no de `os.UserConfigDir()`, que en macOS apunta a `~/Library/Application Support`), para que las imágenes vivan en el mismo repositorio.
- **Consecuencias**: Cambio incompatible para quien tenga perfiles planos o `presets/` (deben moverse a `<id>/profile.yml`). A cambio, el kit completo de definiciones se puede clonar, comparar y revertir con git estándar.

### D20: Imágenes de Proyecto Identificadas por Origen y Contenido, con Recolección por Referencias
- **Contexto**: Aunque la huella digital buscaba que configuraciones idénticas compartieran imagen, `CONTEXT.md` (que nombra la ruta `/workspaces/<workspace>`) se horneaba en la última capa y alimentaba la huella, así que cada workspace obtenía su propia imagen. Además, el archivo compose se generaba antes de calcular la huella: compose construía `<workspace>:local` mientras `devcontainer.config.json` registraba una etiqueta que nunca existía, de modo que la caché jamás acertaba. Cada recompilación dejaba la imagen anterior huérfana, `workspace destroy` no eliminaba la imagen, y `config clean images` borraba también las imágenes nombradas reutilizables. Tras actualizar la CLI, los proyectos seguían compilando archivos generados por la versión anterior sin aviso.
- **Decisión**:
  1. `CONTEXT.md` se genera en el directorio de construcción para todos los modos y el compose lo monta en `/home/devuser/CONTEXT.md:ro` (`domain.ContextMount`). El Dockerfile no contiene nada específico del workspace. Como ya no viaja en la imagen, describe también lo heredado: los módulos del perfil remoto (`mode=profiles`), los de una imagen nombrada (leídos de su etiqueta) y los del padre en una construcción derivada.
  2. La etiqueta de una imagen de proyecto es legible y depende solo del origen y del contenido: `devcontainer-cli/<origen>-<huella[:8]>:latest` (`domain.ContentImageTag`). El origen es el perfil (o perfiles compuestos unidos con `-`) o `custom`. El nombre del workspace nunca aparece.
  3. `Plan` calcula la huella antes de generar el compose, así que compose, configuración y caché nombran la misma imagen.
  4. Toda imagen lleva etiquetas Docker `kind` (`project` o `named`), `origin`, `modules`, `fingerprint` y `cli-version`. Los bloques `LABEL` se excluyen de la huella, por lo que un cambio solo de versión de la CLI no cambia la identidad de la imagen.
  5. Recolección por referencias (`PruneService.CollectProjectImages`): tras cada compilación, `workspace up --build`, `update` y `destroy` se eliminan las imágenes construidas por la CLI (`devcontainer-cli/*` o sin etiqueta) que ningún proyecto registrado en `images.json` ni ningún contenedor utiliza. Solo se recolectan imágenes con la etiqueta `owner` de este registro (`domain.RegistryOwnerID`, derivada del directorio de configuración): el daemon puede compartirse con otros usuarios, ejecuciones con `sudo` u otros `XDG_CONFIG_HOME`, cuyo `images.json` no conoce estos proyectos. Las imágenes anteriores a esta etiqueta (incluidas las antiguas `<workspace>:local`) nunca se recolectan solas; se eliminan una vez con `config clean images`. El proyecto se registra antes de compilar. Las imágenes descargadas (`ghcr.io/...`) y las nombradas nunca se recolectan automáticamente. Las imágenes sin etiqueta se eliminan por ID.
  6. `config clean images` y `config clean all` conservan las imágenes nombradas salvo confirmación explícita en una pregunta aparte; `--yes` por sí solo nunca las elimina. Nombrar una referencia explícita sí la elimina. `image remove` se niega mientras un proyecto o contenedor use la imagen y reporta un fallo de `docker rmi`.
  7. `workspace up` e `inspect status` comparan los archivos generados (Dockerfile sin `LABEL`, scripts embebidos y tabla de volúmenes compartidos `shared-volumes-entries`) con lo que generaría la versión actual de la CLI y, si difieren, sugieren `devcontainer-cli workspace init --no-interactive --build`.
  8. `Preflight` reescribe los scripts embebidos cuyo contenido cambió, de modo que regenerar elimina la advertencia de compilación desactualizada (el directorio de construcción es generado y nunca se edita a mano).
- **Consecuencias**: Proyectos con el mismo contenido comparten una sola imagen y el último en irse la elimina. Limitación conocida: `workspace up --build` y `update` reconstruyen con la etiqueta ya calculada; si el padre de un proyecto derivado cambió, la etiqueta solo se renueva al regenerar (`workspace init --no-interactive --build`). Ninguna recompilación deja imágenes huérfanas. Cambio incompatible: las imágenes se renombran en la siguiente generación y `CONTEXT.md` pasa a montarse; los proyectos existentes deben regenerarse. Los contenedores de modo `profiles` e `image` reciben ahora un `CONTEXT.md` exacto para el proyecto.

### D21: Perfil como Plantilla de Proyecto
- **Contexto**: Un perfil solo agrupaba módulos, scripts, puertos y habilidades, y los servicios declarados en archivos antiguos se ignoraban. Para describir un caso de uso completo (por ejemplo, Node.js con PostgreSQL, una caché y variables de entorno) había que repetir banderas en cada proyecto.
- **Decisión**:
  1. `catalog.Profile` acepta `image`, `services`, `volumes` y `env`, con el mismo significado que en `devcontainer.config.json`. `domain.ApplyProfileTemplate` los aplica al proyecto; las banderas explícitas (incluido `--mode`) prevalecen, igual que con los módulos. Las variables de `env` del proyecto se reenvían al contenedor (`NOMBRE=${NOMBRE:-}`), además de quedar en `.env`.
  6. Aplicar un perfil solo con módulos deshace la imagen o derivación de un perfil anterior. Bajo `mode=profiles` la plantilla nunca cambia el modo. En `workspace auto-init` la plantilla es aditiva: sus módulos y servicios se suman a los detectados y explícitos. El asistente reporta una plantilla inválida en lugar de ignorarla.
  2. Un perfil con `services` reemplaza los servicios del proyecto; uno sin ellos los vacía en `mode=custom`, como antes.
  3. `image` sin `modules` deja el proyecto en `mode=image` con la imagen resuelta (definición nombrada o referencia de registro); con `modules`, el proyecto se construye derivado de esa imagen (D22).
  4. Al componer perfiles se unen servicios y volúmenes, y se rechazan valores de `env` contradictorios o imágenes de partida distintas.
  5. `workspace auto-init --profile` falla ante un perfil inválido en lugar de ignorarlo.
- **Consecuencias**: Los perfiles describen proyectos completos y reutilizables, mientras las imágenes nombradas siguen siendo el artefacto compartible de herramientas (D16, D20).

### D22: Imágenes Derivadas (`from`) como Artefacto Compartible
- **Contexto**: Una imagen compartible de herramientas (por ejemplo, base + JDK + Android SDK + adb) debía reconstruirse completa desde `ubuntu`, y un perfil no podía partir de ella y añadir módulos. `image create --from-profile` además ignoraba los perfiles de usuario y no copiaba sus scripts, y `ImageDef` arrastraba campos `dockerfile`/`files` sin uso.
- **Decisión**:
  1. `ImageDef.From` y `DockerfileConfig.From` aceptan el nombre de otra definición o una referencia de registro de una imagen construida por la CLI. El linaje se resuelve en cada generación (`domain.ResolveImageParent`): desde las definiciones (siguiendo `from`, rechazando ciclos) o desde la etiqueta `modules` de la imagen.
  2. El Dockerfile derivado comienza con `FROM <padre>`, reasigna UID/GID de `devuser` si difieren del anfitrión (y re-asigna cada ruta del sistema que el padre le había dado, como los directorios de `sysconfig` de Python o `/opt/android-sdk`), renderiza solo los módulos ausentes en el padre más `cleanup`, y emite el entorno de todo el linaje (`PATH` se escribe completo sobre el `PATH` del sistema, sin extender el del padre, para no duplicar entradas; la línea que carga `~/.dc-env.sh` solo se agrega a cada rc si falta). La etiqueta `modules` lista el linaje completo y `module-options` sus opciones no predeterminadas en JSON, por lo que las cadenas son ilimitadas y heredan las opciones. Pedir un módulo que el padre ya tiene con otras opciones es un error.
  - En `mode=image` (sin construcción) el entrypoint reasigna `devuser` al dueño del workspace al arrancar (`stage_identity`) y `reown_image_paths` re-asigna las rutas de la imagen fuera del home; omite montajes, el workspace y `/mnt/shared`.
  3. El padre debe existir localmente: una definición se construye antes (`image build <padre>`, sugerido en el error); una referencia de registro se descarga. Ambos deben cumplir el contrato de imagen (D17). Si la imagen local de una definición ya no coincide con su `image.yml` (editado sin reconstruir), la construcción derivada se detiene pidiendo `image build <padre>`. `image remove` se niega mientras otra definición, un perfil o un proyecto deriven de la imagen.
  4. En proyectos derivados, el ID de contenido del padre alimenta la huella, de modo que reconstruir el padre bajo la misma etiqueta produce una nueva imagen de proyecto en lugar de una obsoleta.
  5. Un perfil con `image` y `modules` produce un proyecto derivado; `image create --from` y `--modules` crean definiciones derivadas; `--from-profile` lee perfiles de usuario y copia sus scripts junto a `image.yml`. Se eliminan `ImageDef.Dockerfile` y `ImageDef.Files`.
  6. Se agrega el módulo `android-sdk` (requiere `java-temurin`) como primer caso de imagen compartible.
- **Consecuencias**: Las imágenes compartibles se componen por capas sin recompilar lo heredado, y los perfiles describen casos de uso sobre ellas. Eliminar una imagen padre con hijas falla en Docker y se reporta (D20). Un proyecto en `mode=image` (sin derivación) no reconstruye la imagen: es el entrypoint (`stage_identity`) el que alinea `devuser` con el dueño del workspace al arrancar.

### D23: Cierre del Asistente: `up` y Menú de Acceso
- **Contexto**: Tras construir o descargar la imagen, el asistente terminaba con un texto que sugería `access ssh --setup`, y el usuario debía ejecutar por separado `workspace up` y elegir cómo entrar.
- **Decisión**:
  1. En modo interactivo, tras el paso de compilación/descarga el asistente pregunta si ejecutar `docker compose up -d` (por defecto sí) mediante `LifecycleService.Up`, solo si hay imagen: la compilación o descarga acaba de ejecutarse, o se reutilizó la imagen local en caché. Si se rechaza o se omite la compilación no se pregunta por `up` ni por el menú, para que `up -d` no compile de forma implícita; solo se imprime la pista. Un fallo de `up` es un error del comando.
  2. Si `up` se ejecutó, un único menú ofrece SSH efímero (`access ssh --ephemeral`), SSH creando clave y registrando el host (`access ssh --setup`), shell (`access shell`) o ninguno. La sesión es el último paso porque bloquea.
  3. Los comandos de acceso se ejecutan construyendo `newSshCommand` o `newShellCommand`, analizando sus banderas y llamando a su `RunE` directamente (nunca `Execute`, que recurre a `os.Args` cuando los argumentos son nulos); la capa de comandos no importa `infra/docker` ni `os/exec`. Una sesión que termina con error es solo una advertencia, porque la generación ya tuvo éxito.
  4. Con `--no-interactive` (incluido `agent create`) no se pregunta nada y se imprime solo la pista con `workspace up` y los comandos de acceso.
- **Consecuencias**: Un solo `workspace init` puede terminar con el contenedor en ejecución y una sesión abierta. Las pistas nombran únicamente comandos que no preguntan.

### D24: `base` es una Variante Publicada
- **Contexto**: El asistente en modo `profiles` solo listaba perfiles con `Remote: true`, y `base` quedaba fuera aunque CI ya publica `devcontainer-base:latest` desde ese perfil.
- **Decisión**: `base` lleva `Remote: true` y está en `types.RemoteVariants`, por lo que es la opción sin lenguaje del selector. No se agrega a las matrices `build-single`/`build-combo`: lo construye `build-base-cache`, y duplicarlo compilaría la misma imagen dos veces. `TestRemoteVariantsAreBuiltByCI` verifica el contrato.
- **Consecuencias**: Si `devcontainer-base` dejara de ser el perfil `base`, el selector ofrecería una imagen distinta de la esperada.

### D25: Contrato de Entorno para Scripts de Perfil
- **Contexto**: Los scripts `start` y `service` se ejecutan con `su - devuser`, que vacía el entorno, por lo que no tenían forma de conocer la ruta del proyecto. Los autores de perfiles la adivinaban (`${WORKSPACE:-/workspaces}`) y escribían en `/workspaces`, que pertenece a root; si además declaraban el script como `build`, la construcción fallaba en su propia capa con `Permission denied`, sin indicar la causa.
- **Decisión**: El entrypoint exporta `DC_WORKSPACE_DIR`, `DC_WORKSPACE` y `DC_SCRIPT_PHASE` a los scripts `start` y `service` mediante `script_env`; los scripts `build` reciben solo `DC_SCRIPT_PHASE=build`. El prefijo `DC_` es el mismo de `~/.dc-env.sh`. `domain.LintCustomScript` advierte, sin bloquear, cuando un script `build` referencia el proyecto. Los ejemplos de la habilidad `devcontainer-cli` (`skills/devcontainer-cli/examples/`) se cargan y validan en `TestSkillExampleProfilesAreValid` y `TestSkillExampleImagesAreValid`.
- **Consecuencias**: Las variables `DC_*` son API pública de los perfiles de usuario y no deben renombrarse. Las imágenes construidas antes de este cambio no las exportan, por lo que los scripts deben buscar el proyecto por su cuenta cuando `DC_WORKSPACE_DIR` está vacío (patrón documentado en la habilidad). La advertencia puede dar falsos positivos (una ruta dentro de una cadena), por eso no es un error. Como cambian el `entrypoint.sh` y la línea `RUN` de los scripts `build`, los proyectos `custom` existentes aparecen como construcción desactualizada hasta reconstruirlos (`workspace up --build` o `workspace update --rebuild`).

### D26: Autocompletado de Imágenes Filtrado por Origen
- **Contexto**: Los subcomandos de `image` y la bandera `--image` no ofrecían autocompletado, a diferencia de `--container` o de los subcomandos de `profile`. Además, `image build` rechaza las definiciones remotas, e `image pull` sobre una definición `build` intentaba descargar `devcontainer-cli-img/<name>`, una etiqueta que nunca se publica, y fallaba con un error de contrato confuso; ofrecer todos los nombres sugería valores que fallan.
- **Decisión**: `service.ImageService.Names(sources...)` lista los nombres leyendo únicamente los manifiestos `image.yml`, sin consultar al daemon de Docker, para que TAB no espere a `docker inspect`. `image build` ofrece solo definiciones `build`, `image pull` solo definiciones `remote`, e `info`, `remove`, `export` (primer argumento), `image create --from` y `--image` (en la raíz, `workspace init` y `agent create`, es decir, todo comando que registra `addGenerateFlags`) ofrecen todas. `image pull` rechaza una definición `build` con un error no interactivo que indica `devcontainer-cli image build <name>`, igual que `image build` ya rechazaba las remotas. El segundo argumento de `export` completa directorios del host. `image create --from-profile` completa perfiles y `--modules` usa `completeCSV`.
- **Consecuencias**: Un manifiesto sin `source` cuenta como `build` (`domain.ImageDef.EffectiveSource`). Una referencia de registro sigue siendo válida en `--image` y `--from`, aunque no se ofrezca.

### D27: Definiciones de Imagen en el Asistente de Workspace y en `run`
- **Contexto**: Una definición de imagen solo llegaba a un proyecto mediante `--mode image --image <name>` o el campo `image` de un perfil; el asistente de `workspace init` no ofrecía el modo `image` y `run` solo descargaba la imagen publicada de un perfil. Además, `applyGenFlags` resolvía el nombre de la definición a su etiqueta y luego la sobrescribía con el valor crudo de `--image`, de modo que `--mode image --image <definición>` apuntaba a una imagen inexistente, y una definición `build` nunca construida no fallaba hasta arrancar el contenedor. Por último, una definición `remote` llegaba a Docker sin verificar el contrato de imagen (D17), y reabrir el asistente en un proyecto `mode=image` que usaba una referencia de registro cambiaba su imagen o su modo sin avisar.
- **Decisión**:
  1. `service.ImageService.Available(name)` resuelve una definición a la referencia ejecutable: la `ref` de una definición `remote` (se descarga al usarla) o la etiqueta de una `build` ya construida; si no está construida, falla con un error no interactivo que indica `devcontainer-cli image build <name>`. `Ready(name)` añade, para una definición `remote`, la descarga y la verificación del contrato de imagen (D17) reutilizando `image pull`. `RunnableRef` reconoce una definición por su nombre o por la referencia a la que resuelve (lo que guardan el asistente y el campo `image` de un perfil) y le aplica `Ready`; una referencia de registro ajena queda intacta, y un `image.yml` mal formado se reporta en lugar de tratarse como referencia. Un nombre sin etiqueta ni registro (por ejemplo `andriod`) que no coincide con ninguna definición es un error con la sugerencia de `devcontainer-cli image list`, no una imagen de Docker Hub: para usar una imagen de registro se escribe con su etiqueta (`ubuntu:24.04`).
  2. La imagen de un proyecto `mode=image` se resuelve y verifica una única vez en `GenerateService.Validate` (D34), donde confluyen `--image`, el asistente, el campo `image` de un perfil y `workspace auto-init`.
  3. El asistente de workspace ofrece un cuarto modo, `image`, cuando existen definiciones o el proyecto ya está en `mode=image`. Un selector de definiciones reemplaza el campo libre "Image name:" y valida con `Available` (los campos de selección del asistente ahora respetan `Validate`). El modo omite módulos, habilidades y Dockerfile; conserva servicios, puertos, volúmenes y volúmenes compartidos. Al reabrir el asistente se preselecciona la definición cuya referencia coincide con la imagen del proyecto; si ninguna coincide, la primera opción, preseleccionada, es "keep <referencia>", que conserva la imagen actual.
  4. `run --image <name>` y `agent run --image <name>` son excluyentes con `--profile` (con un error propio, no el genérico de Cobra) y rechazan `--registry`, que solo aplica a `--profile`; con `--no-interactive` se exige uno de los dos. En modo interactivo, si hay definiciones y no se pasó `--registry`, primero se pregunta el origen (perfil o imagen) y el selector vuelve a preguntar mientras la definición elegida no esté construida. Antes de `docker run` se llama a `Ready`. El contenedor se llama `dc-<name>` por defecto y la etiqueta quick-run guarda el origen calificado (`profile:<id>` o `image:<name>`; un valor sin prefijo, anterior a este cambio, se lee como perfil): un contenedor existente solo se reutiliza para el mismo origen, de modo que un perfil y una definición con el mismo nombre no comparten contenedor.
  5. El asistente de `profile create` no cambia: un perfil sobre una imagen se sigue escribiendo a mano en `profile.yml`.
- **Consecuencias**: El modo `image` falla temprano y con una acción concreta en lugar de hacerlo en `docker compose up` o `docker run`. Cada generación de un proyecto con una definición `remote` vuelve a ejecutar `docker pull`, que es inmediato si la imagen no cambió.

### D28: Aislamiento de Red (/28), Vinculación Predeterminada a `127.0.0.1` y Conectividad Bajo Demanda
- **Contexto**: Publicar puertos directamente sobre `0.0.0.0` en `docker-compose.yml` expone servicios de desarrollo o bases de datos a toda la red local y provoca colisiones constantes (`3000`, `5432`, `8080`) entre proyectos paralelos. Al mismo tiempo, tanto desarrolladores como agentes necesitan alcanzar servicios internos (`postgres`, apps web), exponer servicios del host hacia el contenedor (LLMs o bases locales) o interconectar stacks separados sin recrear contenedores.
- **Decisión**:
  1. **Subred `/28` privada por proyecto (`domain/subnet.go`)**: Cada workspace crea su red `<workspace>-network` seleccionando mediante `FindFreeSubnet` una subred `/28` libre (`172.25.x.y/28`, `172.26–254.0.0/28` o `10.x.0.0/28`), ignorando su propia red al regenerar para evitar derivas. Por defecto `compose.yml` no publica ningún puerto al host (incluido el puerto `22` interno de OpenSSH en `<workspace>-devcontainer-ssh`).
  2. **Vinculación estricta a `127.0.0.1` en todas las fronteras**:
     - `--ports` (`domain.BindLoopback`): prefija `127.0.0.1:` automáticamente a cualquier mapeo sin IP explícita, permitiendo salir del loopback únicamente cuando el usuario nombra una interfaz concreta.
     - `access forward` / `agent forward` (`service.PortForwardService`): construye `ssh -N -L 127.0.0.1:<local>:<target>:<container>` explicitando `127.0.0.1` (evita doble escucha IPv4/IPv6 en `127.0.0.1` y `::1` y preserva *Secure Context* en navegadores) salvo que se pase `BIND:<spec>`. Si `-c` apunta a un servicio sin `sshd` (`postgres`, `valkey`), enruta automáticamente usando el `devcontainer-ssh` del stack como salto puente.
     - Túneles reversos (`reverse:` / `--reverse`, `ssh -N -R`): confinados a `127.0.0.1` dentro del contenedor (`GatewayPorts=no` en `sshd`) para no exponer servicios del host hacia otros contenedores de `<workspace>-network`; rechaza `BIND:` y `--service`, y advierte en puertos de contenedor `< 1024` porque el listener lo abre `devuser`.
  3. **Router HTTP local (`access route` / `devcli-router`)**: Administra un único contenedor global `caddy:alpine` (`devcli-router`) cuyos puertos publicados en el host se atan estrictamente a `127.0.0.1:80`, `127.0.0.1:443` y API de administración `127.0.0.1:2019` (`Origins: 127.0.0.1:2019`, `localhost:2019`). Conecta el router en caliente a `<workspace>-network` y asigna `<workspace>-<puerto>.devcli.localhost` (resuelto nativamente a `127.0.0.1` sin editar `/etc/hosts`). `route add` corre en primer plano y desregistra la ruta al recibir `SIGINT`/`Ctrl+C`.
  4. **Acoplamiento entre stacks (`access network`)**: `connect`/`disconnect` adjunta o desacopla contenedores Docker externos a `<workspace>-network` en caliente con soporte de alias DNS (`--alias`) sin modificar archivos Compose ni publicar puertos en el host.
- **Consecuencias**: Múltiples proyectos coexisten con los mismos puertos internos sin conflictos ni exposición accidental en LAN; todas las fronteras mantienen el tráfico encerrado en `127.0.0.1` salvo petición explícita del usuario.

### D29: Tailscale en el Host o Gateway Desacoplado frente a Sidecar Embebido
- **Contexto**: Se evaluaron tres integraciones de Tailscale acopladas al stack: un *sidecar* con `network_mode: service:tailscale` (obliga a mover `networks`/`ports`/`hostname` fuera de `devcontainer-ssh`, amplía `compose.ServiceDef` y deja vacío `.NetworkSettings.Networks`, rompiendo la resolución de IPs de `SshService`, `InspectService`, `RouterService` y `via`), un *subnet router* por proyecto (modo kernel con `/dev/net/tun`, `NET_ADMIN` e `ip_forward` en cada stack, y aprobación manual de rutas) y un módulo Dockerfile (solo `mode=custom`, con arranque privilegiado en `entrypoint.sh`, que ejecuta `services.d/` como `devuser`).
- **Decisión**:
  1. Tailscale queda fuera del Dockerfile y del `docker-compose.yml` generados; no hay servicio Compose ni módulo.
  2. El flujo principal es **Tailscale en el host** (`access ssh via`, `access forward`/`agent forward`, `forward_ports`, `ssh -L`/`tailscale serve`); la alternativa sin instalación en el host es un **contenedor gateway `tailscale/tailscale` único** conectado bajo demanda con `access network connect`/`disconnect` (rango `172.25.0.0/16` de `subnet.go`). Documentado en `.docs/tailscale.md`, `UTILITIES.md`, `MANUAL.md`, `README.md` y `skills/devcontainer-cli/references/tailscale.md`, sin enlazar nunca a `0.0.0.0` por defecto y priorizando *Secure Contexts* (`localhost` o `tailscale serve` HTTPS).
- **Consecuencias**: Cero cambios en Go, en la generación, en los modos de compilación y en los permisos de los devcontainers. Con el gateway hay que aprobar `TS_ROUTES` y desconectarlo antes de `workspace down` o `agent destroy`. Un aislamiento *Zero-Trust* por proyecto sin `/dev/net/tun` ni SSH en el host reabriría la evaluación de `network_mode: service:tailscale`.

### D30: Infraestructura Centralizada de Autocompletado Remoto por SSH y Sonda Única de Estado
- **Contexto**: Cada `<TAB>` de los subcomandos `via` ejecutaba `EnsureDocker()` y abría una conexión SSH nueva sin caché ni límite de tiempo, bloqueando la terminal segundos ante hosts lentos o inalcanzables; los autocompletados locales ejecutaban `docker version` sin necesidad, y `SshService.ContainerLiveness` hacía dos llamadas (`ListContainers` y `ContainerNetworkIPs`) antes de cada sesión o túnel.
- **Decisión**:
  1. El modo de autocompletado vive en `internal/infra/docker` (`docker.WithRemoteCompletion(host, fn)`, `docker.PrewarmRemoteCompletion(host, args)`), expuesto a comandos vía `service.WithRemoteCompletion`, `service.PrewarmRemoteContainers` y `service.PrewarmRemoteContainerUsers` (D2).
  2. En ese modo `DockerCapture` omite `EnsureDocker()`, aplica un límite de `5s` y, para hosts remotos, usa una caché en disco por `(host, args)` en `<os.UserCacheDir()>/devcontainer-cli/completions/` con *stale-while-revalidate*: fresca `3m`, usable `30m` con refresco en segundo plano de `10s` (subproceso `Setsid: true` atendido en `main.go`, `hostEnvFor(host)` explícito, escritura atómica); un fallo de caché que agota los `5s` también dispara el refresco.
  3. Precalentamiento encadenado en `completeViaArgs`: al completar `<host>` se precalientan sus contenedores; al completar `<container>`, sus usuarios (`/etc/passwd`).
  4. Solo en `completionEnv(host)` se usa un envoltorio `ssh` en `<cacheDir>/devcontainer-cli/ssh-bin/` con `BatchMode=yes` y `ConnectTimeout=4`, sin `ControlPersist` y sin tocar `~/.ssh/config` (D13).
  5. El mismo modo cubre `--user` y `--alias` en SSH y `forward` (locales y `via`), los puertos de `[port_mapping]` extraídos de `.Ports` de `docker ps` (sin el `22`, con `forward_ports` del proyecto en local y conservando `reverse:`/`r:`), y los autocompletados locales que consultan Docker (`completeContainerPath`, `managedContainerNames`, `completeManagedContainerArgs`, `completeManagedImageArgs`, `completeAnyContainerArgs`, `completeForwardArgs`).
  6. `InspectService.ContainerStateAndIPs` obtiene `.State.Status` y `.NetworkSettings.Networks` en un solo `docker inspect`, distinguiendo un contenedor ausente (`No such object`/`No such container`) de un fallo del daemon.
- **Consecuencias**: El autocompletado remoto precalentado responde en ~10 ms sin abrir SSH; ningún fallo de red o daemon lento congela la shell más de `5s`; cada conexión ahorra un `docker ps`; todo autocompletado nuevo hereda el comportamiento envolviéndose en `service.WithRemoteCompletion`.

### D31: Dominio `container` para el Ciclo de Vida de Contenedores y Purificación de `workspace` (modificada por D40)
- **Contexto**: Los subcomandos `start`, `stop`, `restart` y la opción `--container` de `destroy` vivían bajo `workspace`, a pesar de operar con frecuencia sobre contenedores individuales creados con el antiguo comando raíz `run` o servicios específicos sin relación con el ciclo completo del proyecto. Al mismo tiempo, `run` seguía siendo el único comando operativo en la raíz fuera de los dominios canónicos.
- **Decisión**:
  1. Incorporar `container` como séptimo dominio canónico de recursos (`workspace`, `container`, `access`, `inspect`, `profile`, `image`, `config`) junto a la fachada `agent`.
  2. Agrupar bajo `container` las operaciones centradas en contenedores: `run` (antes comando raíz), `start`, `stop`, `restart` y `destroy`.
  3. En `container start`, `container stop`, `container restart` y `container destroy`, aceptar el objetivo tanto como argumento posicional opcional `[container]` como mediante `-c`/`--container`, con autocompletado filtrado por estado (detenidos en `start`, en ejecución en `stop`, cualquiera en `restart` y `destroy`). Cuando `container start|stop|restart` se invoca sin contenedor, opera sobre el stack Compose del proyecto en el directorio actual; `container destroy` exige siempre un contenedor explícito para evitar eliminaciones accidentales.
  4. Purificar `workspace` para operaciones exclusivas del proyecto (`init`, `auto-init`, `up`, `down`, `destroy`, `compose`, `export`, `import`), retirando `start`, `stop`, `restart` y la bandera `-c`/`--container` de `workspace destroy` (mientras `agent destroy` conserva `-c` para la fachada desatendida).
- **Consecuencias**: El modelo mental separa con claridad los comandos de proyecto (`workspace`) de los comandos de contenedor individual (`container`), desaparecen los comandos operativos planos en la raíz y las sugerencias de error de contenedores detenidos apuntan a `devcontainer-cli container start`.

### D32: Volúmenes Compartidos Declarativos por Módulo con Opt-in Explícito y `config volume`
- **Contexto**: El volumen maestro único (`devcontainer-shared-config`, D7) se montaba por defecto en todo contenedor y acoplaba credenciales de herramientas distintas en un mismo volumen, sin cubrir cachés de compilación y dependencias de lenguajes (`~/.m2`, `~/.gradle`, `~/go/pkg/mod`, `~/.cache/uv`, `~/.cargo`, etc.).
- **Decisión**:
  1. Eliminar por completo `devcontainer-shared-config`, `LabelSharedConfig`, `SharedConfigEntries`, `--shared-config` y `config shared`.
  2. Permitir que cada módulo Dockerfile declare opcionalmente un volumen reutilizable mediante `ModuleSpec.SharedVolume func() *types.SharedVolumeSpec` (`ID`, `Label`, categoría `config` o `cache`, `Entries` y `Env` opcional, p. ej. `UV_LINK_MODE=copy` para `python`, que solo se inyecta cuando el volumen está montado). La especificación no depende de las opciones del módulo: el entrypoint enlaza todas las entradas desde una única tabla común a todas las variantes, así que `~/CONTEXT.md` debe anunciar las mismas rutas (p. ej. `java` siempre declara `~/.m2` y `~/.gradle`). El catálogo (`catalog.AllSharedVolumes()`, `catalog.ResolveModuleSharedVolumes()`) expande dependencias transitivas `Requires` y genera `shared-volumes-entries` como única fuente de verdad en Go.
  3. Usar la nomenclatura `devcontainer-vol-<id>` (etiquetado con `LabelManaged=true` y `LabelSharedVolume=<id>`), montado en `/mnt/shared/<id>` y declarado `external: true` en Compose.
  4. Hacer el montaje estrictamente *opt-in* por proyecto o contenedor (`ComposeConfig.SharedVolumes`, `Profile.SharedVolumes` / `shared_volumes`, bandera CSV `--shared-volumes` con soporte de IDs, `all` y `none`, y paso multiselección en el asistente). Todo `compose up` de la capa de servicio (`LifecycleService.Up`, usado por `workspace up`, `agent create`, `auto-init` y el acceso tras generar, y `SshService.ComposeUp`) lee los volúmenes `external` del compose generado (`domain.ComposeSharedVolumeIDs`) y crea los que falten; si no puede, el error nombra `config volume create <id>` (hoy `volume create <id>`, D40). `container run`/`agent run` falla en vez de dejar que `docker run -v` cree un volumen sin etiquetas, invisible para `config volume list/clean`.
  5. Reemplazar `config shared` por `config volume` (`list`, `create`, `clean`, `sync`, `backup`, `restore`). `sync` y `backup` actúan por defecto sobre categoría `config` (incluyendo `aliases`) y admiten `--all` para incluir `cache`. `sync` y `restore` solo rellenan entradas vacías salvo `--force` (que exige `--yes` sin modo interactivo). Excepción: `sync` siempre reescribe el `alias.sh` del volumen `aliases`, porque se genera desde `config alias` (su fuente de verdad) y `config alias set` indica `config volume sync aliases` para publicar cada cambio. `backup` nunca sobrescribe el zip de salida y lo crea con permisos `0600`. `restore` rechaza symlinks que ocupen el lugar de un volumen o de una entrada (`<vol>/<entrada>`) y archivos que declaren más de 32 GiB sin comprimir. `config clean volumes` y `config clean all` protegen todo `devcontainer-vol-*` salvo `--shared`.
  6. En `entrypoint.sh`, `stage_shared_volumes` procesa solo volúmenes montados en `/mnt/shared/<id>`, solo cambia recursivamente el dueño de un volumen recién creado por Docker (raíz `0:0`); si pertenece a otro UID (otro contenedor que lo comparte) avisa por stderr y no lo toca, para no alternar el dueño de cachés de varios GB en cada arranque ni quitarle escritura al otro contenedor; crea directorios padres con propiedad de `devuser`, cambia el dueño de cada entrada con `chown -h` (nunca sigue un symlink restaurado) y usa `link_or_keep`; `reown_image_paths` excluye `/mnt/shared`; `~/CONTEXT.md` y `get-devcontainer-context` reflejan únicamente los volúmenes montados.
- **Consecuencias**: Cada proyecto o contenedor desechable aísla y elige exactamente qué configuraciones y cachés desea persistir o compartir, sin acoplamiento entre herramientas ni montajes implícitos. Cambio incompatible para configuraciones o scripts previos basados en `--shared-config`, `config shared` o `devcontainer-shared-config`.

### D33: Builder BuildKit Propio (`devcontainer-cli`) con Retorno al Builder `default`
- **Contexto**: Las compilaciones de la CLI usaban el builder `default` de Docker, por lo que su caché de capas se mezclaba con la del resto del sistema: no podía medirse ni liberarse sin afectar a otros proyectos (`docker builder prune`), ni `docker builder prune` podía ejecutarse sin vaciar la caché de los devcontainers.
- **Decisión**:
  1. Compilar en un builder propio `devcontainer-cli` (`domain.BuilderName`, driver `docker-container`), creado de forma idempotente en el primer uso con `docker buildx create --driver docker-container --bootstrap --name devcontainer-cli` (`service.BuilderService`).
  2. Enrutar las compilaciones de Compose con la variable `BUILDX_BUILDER`: `workspace init --build` y `workspace auto-init` (`GenerateService.Build`), `workspace update` y `workspace up` cuando debe compilar (con `--build`, o sin él cuando la imagen etiquetada por la CLI que lista `docker compose config --images` falta en el daemon). En ese caso `up` se divide en `compose build` sobre el builder propio y un único `compose up -d` sin `--build` ni entorno de builder; `SshService.ComposeUp` aplica el mismo enrutamiento. `image build` invoca explícitamente `docker buildx build --load --builder devcontainer-cli` (el `docker build` heredado ignoraría `BUILDX_BUILDER` y rechazaría `--load`), y `docker build` simple en el retorno a `default`. Las etiquetas y labels de las imágenes no cambian (la recolección de D20 sigue intacta).
  3. Usar el builder solo si es utilizable: driver `docker-container`, estado distinto de `error` y `Endpoint` de su nodo igual al destino Docker actual (`$DOCKER_HOST` exacto si está definido; si no, el nombre del contexto actual o su host). Si `create` falla, el builder se vuelve a inspeccionar (creación concurrente).
  4. Compilar en el builder `default`, con un mensaje, cuando: hay un host remoto activo (`SetHostOverride`); alguna referencia de imagen del Dockerfile (`FROM`, `COPY --from=`, `RUN --mount=...,from=`; se omiten etapas, índices, `scratch`, comentarios y cuerpos heredoc) está etiquetada por la CLI (`devcontainer-cli/…`, `devcontainer-cli-img/…`, p. ej. una imagen derivada de D22), contiene `$` o no se resuelve con `docker buildx imagetools inspect` (un builder `docker-container` no ve el almacén de imágenes del daemon); buildx no está disponible; o el builder no es utilizable o no puede crearse. Una compilación nunca falla por causa del builder.
  5. Reintentar una vez en `default`, con una advertencia, toda compilación que falle en el builder propio (su contenedor BuildKit no comparte los mirrors, registros inseguros ni CA del daemon). El reintento se omite ante errores de infraestructura o un contexto cancelado (`docker.Canceled`).
  6. `config builder status` muestra driver, estado, endpoint y uso de caché (`docker buildx du`) sin crear el builder ni medir uno detenido (lo arrancaría). `config clean build-cache` ejecuta `docker buildx prune --force --builder devcontainer-cli` (`--include-active` añade `--all`, `--dry-run` solo muestra el uso, exige `--yes` sin modo interactivo y es informativo si el builder no existe). La categoría se incluye en `config clean all`, y en el selector interactivo de `config clean` (`agent destroy --all` se retiró en D36); solo cuenta cuando el builder está detenido (tamaño desconocido) o reporta espacio recuperable mayor que `0B`. Podar un builder detenido lo arranca.
- **Consecuencias**: La caché de la CLI queda aislada de `docker builder prune` y se poda sin tocar el builder `default`. Limitación aceptada: las compilaciones derivadas, desde imágenes locales o no resolubles y las de hosts remotos siguen en `default`, por lo que su caché no se aísla ni la poda `config clean build-cache`. Costes aceptados: exportación `--load` en imágenes grandes, caché fría en el primer uso, capas almacenadas dos veces (builder y daemon), un contenedor BuildKit residente, una consulta al registro por referencia de imagen distinta y, en el reintento, una doble compilación ante un error genuino del Dockerfile. Un `Dockerfile` obsoleto en el directorio de compilación tras cambiar un workspace de `custom` a `image`/`profiles` solo provoca una sonda o creación inofensiva del builder. Reutilizar la caché del builder en compilaciones derivadas usando el padre como etapa queda fuera de alcance por el riesgo de deriva cuando se poda la caché del padre. Verificado contra un daemon real (Docker Engine con buildx v0.39 y Compose v5.8): Compose respeta `BUILDX_BUILDER` y carga la imagen, la comparación de endpoint, la recompilación con caché, el retorno en compilaciones derivadas y la poda aislada.

### D34: Una Única Puerta de Validación y Escritura para Toda Generación
- **Contexto**: La generación tenía dos pipelines. El asistente, `workspace init --no-interactive` y `agent create` validaban en `commands/generate.go` (`validateConfig`), mientras `workspace auto-init` (`service.InitService`) escribía sin validar: conservaba la subred predeterminada aunque otra red la ocupara (`compose up` fallaba con "Pool overlaps"), no comprobaba el nombre del workspace ni los conflictos de nombres, descartaba el error de un perfil desconocido con `--mode profiles` (incumpliendo D21.5) y sobrescribía un Dockerfile escrito a mano. Además, un `devcontainer.config.json` ilegible se trataba como inexistente y se sobrescribía, y los fallos de escritura se informaban como éxito.
- **Decisión**:
  1. `service.GenerateService.Validate` concentra el nombre del workspace (validez y unicidad), el aviso de módulos de habilidades, la imagen de `mode=image` (D27.2), las reglas de `mode=profiles` (`RequireSingleProfile`, `CheckRemoteVariant`), la subred (`ResolveSubnet`, D28.1) y los conflictos de nombres. Todo camino de generación la invoca antes de escribir; `commands.validateConfig` solo traduce banderas a `ValidateOptions`.
  2. `GenerateService.WriteFiles(paths, plan, config, WriteOptions)` es la única escritura: un archivo no generado por la CLI solo se reemplaza con `--force` o tras confirmar en modo interactivo, y un fallo de escritura es un error del comando.
  3. En `auto-init`, `--profile` con `--mode profiles` nombra la imagen a descargar y se valida como en el asistente; sin ese modo, un perfil desconocido es un error.
  4. Un `devcontainer.config.json` que no se puede leer detiene la generación sin tocarlo.
- **Consecuencias**: Los cuatro puntos de entrada aplican las mismas reglas. `auto-init` no recupera `--force`, que perdió al separarse del asistente: ante un Dockerfile escrito a mano la pista pide eliminarlo y volver a ejecutar.

### D35: Reglas de Capas Verificadas por Pruebas y Descritas como Son
- **Contexto**: Solo `TestCommandsDoNotImportProcessOrInfraAdapters` protegía una regla de capas; `infra/sshdefaults` importaba `domain/types` sin que nada lo detectara, y la documentación afirmaba un dominio "100% puro" que en realidad lee y escribe los archivos de definición de la CLI.
- **Decisión**:
  1. `TestLayersOnlyImportDownward` (`cli/internal/layering_test.go`) recorre `domain`, `infra` y `service` con `go/parser` y falla ante importaciones prohibidas: `domain` no importa `infra`, `service`, `cli`, `os/exec` ni `net/http`; `infra` no importa `domain`, `service` ni `cli`; `service` no importa `cli` y solo usa `os/exec` en `ssh.go`, `portforward.go` y `update_check.go`.
  2. `infra/sshdefaults` mantiene copias propias de `KeyName` y `DevUserHome`; `TestSSHDefaultsMatchTheDomainContract` las iguala a `types.SSHKeyName` y `types.DevUserHome`.
  3. La documentación describe la regla real del dominio: sin procesos ni red, con acceso a sus archivos de definición.
- **Consecuencias**: Una violación de capas falla en CI. Ampliar la lista de excepciones de `os/exec` en `service` exige editar la prueba, lo que hace visible la decisión.

### D36: Fachada `agent` sin Clones ni Barridos Globales
- **Contexto**: `agent list` era `inspect ls` más `--json`; `agent destroy --all` barría todos los recursos gestionados de la máquina (otros proyectos incluidos) desde la fachada pensada para agentes desatendidos, en tensión con D12; `agent exec` no usaba el workspace por defecto aunque toda la documentación pedía `-w`; y el estado de los contenedores solo existía como tabla.
- **Decisión**:
  1. Se retira `agent list`; `inspect ls` gana `--json` (incompatible con `--long`).
  2. Se retira `--all` de `agent destroy` (y `AgentCleanOptions.All`); barrer la máquina es decisión humana mediante `config clean all`.
  3. `agent exec` activa `--workdir` por defecto cuando apunta al devcontainer del proyecto (sin `-c`); `--workdir=false` lo desactiva y con `-c` queda apagado, porque solo el devcontainer tiene ese directorio. `agent exec via` no cambia.
  4. `inspect status --json` imprime las filas (`service`, `name`, `workspace`, `state`, `status`, `ports`, `image`) como arreglo JSON en los tres modos (proyecto, `-c`, `--all`). Para que la salida estándar sea JSON válido, omite la advertencia de compilación desactualizada; la tabla la sigue mostrando.
  5. Se retira `agent ssh`: `access ssh` ya es efímero por defecto, así que el clon solo cambiaba `--no-interactive`. Los agentes usan `access ssh --no-interactive -- <cmd>` (y `access ssh via ... --no-interactive`) para lo que exige SSH real.
- **Consecuencias**: Cambio incompatible para scripts que usen `agent list` (migrar a `inspect ls --json`), `agent destroy --all` (migrar a `config clean all`) o `agent ssh` (migrar a `access ssh --no-interactive`). `agent exec -w` sigue siendo válido.

### D37: `update` Pertenece a `workspace`
- **Contexto**: `image update` recompilaba o descargaba la imagen *de un proyecto* (`--all` recorría los proyectos de `images.json`), aunque el dominio `image` gestiona imágenes independientes de proyecto (D15, D16). Además, los constructores de `workspace export`/`import` se llamaban `newConfigExportCommand`/`newConfigImportCommand`.
- **Decisión**: El comando pasa a `workspace update` con las mismas banderas (`--all`, `--pull`, `--rebuild`, `-c`), sin alias en `image` (D18). Los archivos y constructores se renombran a `workspace_export.go`/`workspace_import.go` y `newWorkspaceExportCommand`/`newWorkspaceImportCommand`. `TestUpdateLivesUnderWorkspace` fija la ubicación.
- **Consecuencias**: Cambio incompatible para scripts con `image update`: se migra a `workspace update`. El dominio `image` vuelve a tratar solo definiciones de imagen. Un proyecto `mode=image` se omite (advertencia, no fallo) en `workspace update`: una definición de imagen se refresca con `image build <name>` / `image pull <name>`, y una referencia de registro con `workspace update -c <container>` seguido de `workspace up`.

### D38: Flujos de SSH y Gramáticas en `service`
- **Contexto**: Tras D34 y D35 seguían en `commands` reglas de negocio: el flujo completo de `access ssh --setup` (`setup_ssh.go`: resolución del destino, arranque del stack, instalación de la clave, escritura del bloque `Host`, verificación), la gramática de túneles de `port_forward.go` y un lector propio de `~/.ssh/config` que no veía el archivo gestionado. Además `workspace import` validaba con reglas propias, la regla "un solo perfil" se repetía en `generate.go` y `run.go`, `agent create` declaraba sus banderas por separado y `config ssh-key --export` copiaba el fragmento de `--setup-external`.
- **Decisión**:
  1. `service.SshSetupService.Run(SshSetupRequest)` ejecuta el flujo de SSH. El comando solo traduce banderas e inyecta el selector de contenedores (`PickContainer`). `config ssh-key --export` usa `EmitRemoteConfig`.
  2. La gramática de túneles pasa a `service` (`TunnelSpec`, `ParseTunnelSpec`, `ParseTunnelSpecs`, `ExtractContainerPorts`). Los alias se leen con `SshService.ConfigHostAliasesFromDisk`, que incluye el archivo gestionado; `TestKnownSSHAliases_IncludesTheManagedConfig` reproduce el defecto.
  3. `domain.ValidateConfigFields` agrupa las reglas sin Docker (workspace, imagen, subred, puertos publicados); la usan `GenerateService.Validate` y `ConfigService.ParseConfigYAML`. `service.ValidatePullProfile` es la regla única de `--profile` que descarga una imagen.
  4. `addConfigFlags` declara una sola vez las banderas de configuración de `workspace init` y `agent create`.
  5. Se retira `agent ssh` (enmienda D36.5).
- **Consecuencias**: `setup_ssh.go` queda en traducir banderas. Cambio incompatible: `agent ssh` pasa a `access ssh --no-interactive`. El mensaje de `--profile` con varios perfiles es común a `mode=profiles` y `container run`.

### D39: Un Solo Canal de Generación y Subred Verificada al Levantar
- **Contexto**: D34 unificó la validación y la escritura, pero `runGenerate` y `InitService.Init` seguían repitiendo cada uno validar → preparar → planificar → escribir → guardar → registrar, y `commands/generate.go` leía y escribía `.gitignore` por su cuenta. Además, un proyecto con una subred guardada que otra red Docker ocupa (generado antes de D34 o en otra máquina) llegaba a `compose up` y fallaba con un "Pool overlaps" sin explicación.
- **Decisión**:
  1. `GenerateService.Generate(cwd, config, GenerateRequest)` es el único recorrido; devuelve `GenerateResult` (plan, rutas, post-scripts). El asistente y `auto-init` lo llaman; las preguntas (asistente, compilar, `.gitignore`, menú de acceso D23) quedan en `commands`.
  2. `GitRepoService.MissingGitignoreEntries` y `AppendGitignore` hacen la E/S de `.gitignore`; el comando solo pregunta.
  3. `LifecycleService.Up` lee `DOCKER_SUBNET` del `.env` generado y, si otra red que no es del workspace la ocupa, falla antes de `compose up` con una subred libre y el arreglo sin preguntas (`compose.subnet` + `workspace init --no-interactive`).
  4. `TestDocumentedSpansNameRealCommands` revisa los comandos citados en prosa sin prefijo; los nombres retirados se listan de forma explícita.
- **Consecuencias**: `generate.go` queda en traducir banderas, conducir prompts y mostrar resultados. Con Docker caído la verificación de subred no bloquea (`ListUsedSubnets` devuelve vacío).

### D40: Dominios `skill`, `volume` y `system`, y Verbos Uniformes
- **Contexto**: `config` mezclaba parámetros globales con recursos propios (`skill`, `volume`) y con mantenimiento de la máquina (`clean`, `builder`, `upgrade-cli`). Además convivían verbos distintos para lo mismo (`ls`/`list`, `rm`/`unset`/`remove`) e `inspect ls` listaba archivos, que es acceso al contenedor y no observabilidad.
- **Decisión**:
  1. `skill` y `volume` pasan a ser dominios de primer nivel (`config skill` → `skill`, `config volume` → `volume`).
  2. Nuevo dominio `system` para el mantenimiento de toda la máquina: `system clean` (antes `config clean`), `system builder` (antes `config builder`) y `system upgrade` (antes `config upgrade-cli`). Se llama `upgrade` y no `update` para no confundirlo con `workspace update`, que actualiza imágenes y no la CLI (D37).
  3. `config` queda solo con parámetros globales (`registry`, `git-init`, `db-user`, `db-password`, `ssh-key`, `ssh-config-file`, `alias`).
  4. Verbos uniformes: `list` y `remove` en todos los dominios (`route ls`/`route rm` → `route list`/`route remove`, `config alias unset` → `config alias remove`). `inspect ls` pasa a `access files`. `workspace` gana `start`, `stop` y `restart` para el stack del proyecto, y `container start|stop|restart` exigen siempre un contenedor: deja de existir el retorno al stack que fijaba D31.3.
  5. `system clean` nunca borra volúmenes compartidos de módulo (`devcontainer-vol-*`); solo `volume remove` los elimina. Desaparece `--shared`: los volúmenes de certificados del router de `access route` (`devcontainer-router-data` y `devcontainer-router-config`) se barren con `--include-active`; se pierde el estado de Caddy (incluida su CA interna), que se recrea en el próximo `access route add`.
  6. El comando raíz ya no genera: sin subcomando muestra la ayuda y rechaza las banderas de generación (`--modules`, `--profile`, …). El asistente vive en `workspace init` y la ruta sin preguntas en `workspace auto-init` o `workspace init --no-interactive`.
  7. `command_tree_test.go` fija los dominios, los verbos canónicos, el contenido de `config` y `system` y el ciclo de vida de `workspace`; `retiredCommands` enumera los nombres anteriores, que solo pueden aparecer en prosa histórica.
- **Consecuencias**: Cambio incompatible en scripts que usen las rutas anteriores, `devcontainer-cli --modules …` en la raíz o `container start|stop|restart` sin contenedor; no se mantienen alias (D36). La raíz agrupa 10 dominios más la fachada `agent`.

### D41: Asistente Guiado por Datos sobre Charm v2
- **Contexto**: El asistente de `workspace init` mostraba cada pregunta aislada: sin indicar en qué parte de la configuración se encontraba el usuario, sin explicar las opciones y sin un resumen antes de escribir. Al volver atrás, las pantallas se apilaban. Además, las bibliotecas de Charm seguían en v1.
- **Decisión**:
  1. `service` declara toda la presentación como datos: `Field.Section`, `Field.Description`, `Option.Description`, `Field.Preview` y el paso de revisión (`FieldReview`). `cli/ui` solo la dibuja, sobre `charm.land/{bubbletea,huh,lipgloss,log}/v2`.
  2. Cada paso es un `tea.Program` propio. Al salir del paso su vista queda en blanco, de modo que la pantalla siguiente (o la anterior, con esc) la reemplaza sin apilarse. La cabecera muestra las secciones (las completas marcadas con ✓) y `Step N of M`, donde M cuenta solo las preguntas y se recalcula cuando una respuesta cambia los pasos siguientes. Cada tipo de pantalla tiene un único pie de teclas, que nombra lo que hace esc en ella (`esc cancel` en el primer paso, `esc back to review` en un paso abierto desde la revisión y `esc back` en los demás) y, en las listas, se muestra la descripción de la opción resaltada. Una lista de más de 10 opciones (`maxVisibleChoices`) indica `↑ N more` arriba y `↓ N more` abajo con las opciones fuera de la vista; como huh no expone su desplazamiento, el modelo del paso lo calcula igual que huh (`TestStepModelCountsChoicesOutOfView`).
  3. El título y la ayuda del paso se dibujan fuera del campo `huh`, que se configura con `WithShowHelp(false)`: en huh v2, un `MultiSelect` sin altura descuenta las líneas de título y descripción de sus filas y oculta opciones. Toda multiselección y toda lista larga recibe una altura explícita (`TestStepModelShowsEveryChoiceOfAShortList`). Entre la ayuda del paso y el campo no hay línea en blanco.
  4. La validación de un texto se muestra cuando la escritura se detiene durante 400 ms (`validationDelay`). Enter siempre valida en el momento y rechaza una respuesta inválida. Los volúmenes extra se validan con `domain.ValidateVolumeSpecs` solo en el asistente: los valores de banderas y de archivos de configuración llegan a compose sin esa comprobación. Puertos y volúmenes muestran una vista previa (`domain.ParsePortSpec`, `domain.ParseVolumeSpec`).
  5. La revisión final agrupa las respuestas por sección y ofrece confirmar, editar una respuesta o cancelar; no se escribe nada antes de confirmar. Tras editar un paso, se vuelven a preguntar los pasos sin respuesta y aquellos cuya semilla cambió desde que se respondieron: sus opciones y su valor inicial calculados sin su propia respuesta (`seedOf`, mediante `State.Without`). Así, cambiar el perfil o el modo vuelve a preguntar los pasos que el perfil precarga (módulos, habilidades, volúmenes), aunque sus opciones no cambien; luego se regresa a la revisión. Abrir una edición guarda una copia de las respuestas (`State.Clone`): esc en el paso editado la restaura y vuelve a la revisión, aun si la edición avanzó a pasos nuevos y regresó, de modo que ningún cambio a medias llega a la revisión. `reduce` filtra los volúmenes compartidos elegidos contra el borrador terminado (tras la plantilla del perfil, la referencia de imagen y la variante remota), el mismo del que `sharedVolumesStep` toma sus opciones.
  6. Las banderas dadas junto al asistente siguen prevaleciendo sobre sus respuestas después de la revisión, y la revisión lo indica (`GenerateService.OverridingFlags`).
  7. Los prompts sueltos (`ui.Select`, `ui.Multiselect`, `ui.Input`, `ui.Confirm` y `ui.Prompt`, que `Console.Prompt(service.Field)` expone para un campo con `Description`, `Validate` o `Preview`) usan el mismo modelo de paso del asistente sin la cabecera de progreso: título y ayuda, ayuda de la opción resaltada, marcas de desplazamiento, validación tras la pausa y pie de teclas. esc cancela (`ui.ErrCancelled`); no hay vuelta atrás. Solo un `Select` suelto de más de 10 opciones admite filtrar escribiendo (`/`); el asistente y `Multiselect` nunca filtran. Mientras se filtra, las marcas de desplazamiento se reemplazan por líneas en blanco (no pueden contar las filas filtradas) y esc limpia el filtro en lugar de cancelar, devolviendo la lista completa desde su inicio. Las etiquetas de una lista filtrable pierden sus códigos de color ANSI, porque huh filtra sobre la etiqueta cruda. Un servicio que necesita la ayuda de un campo suelto lo pide con `confirmField`, que usa la capacidad opcional `FieldPrompter` (`Prompt(Field)`) cuando el prompter la tiene y cae en `Confirm` si no; así la interfaz `Prompter` no cambia (la confirmación de `git init` la usa). Un prompt suelto respondido deja en pantalla una línea de eco (`✓ Título respuesta`) para que el historial del terminal conserve lo elegido; los pasos del asistente siguen quedando en blanco al salir.
- **Consecuencias**: `TestEveryWizardStepExplainsItself` exige `Section` y `Description` en cada paso de `workspace init`, y `TestSelectableEntriesHaveDescription` exige `Description` en cada módulo o servicio seleccionable. La firma de `Prompter.Wizard` y el modo no interactivo no cambian; `workspace init` rechaza `--force-prompt` junto con `--no-interactive`, ya que la primera abre el asistente. `profile create` es un asistente completo (`GenerateService.ProfileWizard`): secciones Profile, Modules, Scripts, Agent skills y una revisión cuya fila de confirmación guarda el perfil (un `FieldReview` puede nombrar esa fila con una opción `ReviewConfirm`). El id se valida mientras se escribe (formato y que no exista otro perfil con ese id) y los scripts se piden como una lista `ruta[:when]` separada por comas, con vista previa. El asistente reducido `SelectSkills` (`workspace init` cuando las banderas resolvieron todo menos las habilidades) no tiene revisión. Un terminal que nunca responde a la consulta del fondo retrasa el primer color hasta que vence la espera de lipgloss.

### D42: `CHANGELOG.md` Obligatorio por Versión y Retiro de Redis
- **Contexto**: Las notas de GitHub solo listan títulos de PR y no avisan de los cambios incompatibles antes de actualizar. El primer caso es el retiro de Redis, reemplazado por Valkey.
- **Decisión**:
  1. `CHANGELOG.md`, en la raíz y en inglés (es salida de la CLI), tiene una sección `[Unreleased]` y una por versión, con categorías fijas. `domain.ParseChangelog` es la única validación: la usan `TestRepositoryChangelogIsValid`, `cli-release.yml` y el comando.
  2. `system upgrade changelog` muestra los cambios entre la versión instalada y la última. Falla si la versión no incluye el archivo, si es inválido o si no tiene la sección de esa versión. `--file` valida un archivo local sin usar la red.
  3. `cli-release.yml` valida la sección de la versión antes de compilar y adjunta el archivo a la release. También se exige en las versiones preliminares.
  4. `system upgrade` rechaza argumentos: un subcomando mal escrito no debe instalar nada.
  5. Los ids `redis` y `redis-client` no se migran: cambiarían el host y el volumen de datos sin aviso. El error nombra el reemplazo.
- **Consecuencias**: Cambio incompatible para proyectos y perfiles con Redis. Las versiones hasta la 1.27.0 no tienen changelog y el comando remite a sus notas en GitHub.
