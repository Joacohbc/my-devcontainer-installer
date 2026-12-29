# Modelo del Dominio y Catálogo

Este documento describe las entidades principales, la taxonomía de módulos y servicios, el modelo de perfiles y la máquina de estados del ciclo de vida de los contenedores en `devcontainer-cli`.

---

## 1. Entidades Principales del Dominio

```mermaid
classDiagram
    class DevcontainerConfig {
        +BuildMode Mode
        +string Image
        +string Workspace
        +DockerfileConfig Dockerfile
        +ComposeConfig Compose
        +map Env
        +SkillsConfig Skills
        +[]CustomScript CustomScripts
    }

    class ModuleSpec {
        +string ID
        +string Label
        +string Description
        +string Category
        +[]string Requires
        +[]string Conflicts
        +[]string CopyFiles
        +ProvidesEnvFunc ProvidesEnv
        +RequiresEnvFunc RequiresEnv
        +ContextFunc Context
        +RenderFunc Render
        +SharedVolumeFunc SharedVolume
        +ServiceFilesFunc ServiceFiles
    }

    class ServiceSpec {
        +string ID
        +string Label
        +string Description
        +string UICategory
        +RenderContextFunc Render
        +ContextFunc Context
    }

    class Profile {
        +string ID
        +string Name
        +[]string Modules
        +[]CustomScript Scripts
        +string Image
        +[]SelectedService Services
        +[]string Volumes
        +[]string SharedVolumes
        +map Env
        +[]string Skills
        +bool Remote
        +string Dir
    }

    class ImageDef {
        +string Name
        +string Label
        +string Tag
        +ImageSource Source
        +string Ref
        +[]SelectedModule Modules
        +[]CustomScript Scripts
        +string Dockerfile
        +[]string Files
    }

    DevcontainerConfig "1" *-- "many" ModuleSpec
    DevcontainerConfig "1" *-- "many" ServiceSpec
    Profile "1" o-- "many" ModuleSpec
    ImageDef "1" o-- "many" ModuleSpec
```

### `DevcontainerConfig`
Entidad raíz que representa la configuración completa persistida en `devcontainer.config.json` para un proyecto:
- `Mode`: estrategia de compilación (`custom`, `profiles` o `image`).
- `Image`: nombre o etiqueta de la imagen Docker final (`devcontainer-cli/<origen>-<fp8>:latest`, imagen remota de GHCR, o imagen nombrada `devcontainer-cli-img/<name>:<tag>`).
- `Workspace`: identificador limpio del espacio de trabajo derivado del nombre del directorio del proyecto.
- `Dockerfile.Modules`: lista ordenada de identificadores de módulos Dockerfile activados.
- `Compose.Services`: lista de identificadores de servicios Compose complementarios (bases de datos, motores).
- `Compose.SharedVolumes`: lista *opt-in* de identificadores de volúmenes compartidos por módulo (`devcontainer-vol-<id>`) montados en `/mnt/shared/<id>`.
- `Compose.Subnet`: subred IPv4 asignada para la red privada del stack (por defecto `172.25.0.0/28`).
- `Env`: mapa clave-valor de variables requeridas por los módulos y servicios.
- `Skills`: configuración de habilidades de agente seleccionadas y modo de instalación (`manual` o `auto`).
- `CustomScripts`: scripts adicionales definidos por el usuario o provistos por perfiles.

### `ImageDef`
Entidad que representa una imagen reutilizable e independiente de proyectos, persistida en `~/.config/devcontainer-cli/images/<name>/image.yml`:
- `Name`: identificador único de la imagen (`[a-z0-9][a-z0-9_-]*`).
- `Tag`: etiqueta de versión (por defecto `latest`).
- `Source`: origen de la imagen (`build` para compilación local con módulos/scripts, o `remote` para consumir un registro externo).
- `Ref`: referencia externa completa cuando `Source` es `remote` (ej. `ghcr.io/org/devcontainer:v1.0`).
- `Modules`: módulos Dockerfile integrados en la imagen base.
- `Scripts`: scripts personalizados de compilación.
- `Namespace`: las imágenes locales construidas se etiquetan bajo `devcontainer-cli-img/<name>:<tag>` para aislarlas del ciclo de vida de los proyectos.

### `UserSkillManifest` y `DiscoveredSkill`
Entidades asociadas a habilidades de asistente definidas por el usuario (`~/.config/devcontainer-cli/skills/<id>.yml`):
- `UserSkillManifest`: manifiesto en formato YAML que especifica identificador normalizado (`ID`), etiqueta descriptiva (`Label`), origen Git o URL (`Ref`), selector secundario opcional (`Skill`), módulos requeridos (`RequiresModules`) y directiva de orientación contextual para `~/CONTEXT.md` (`Context.Title`, `Context.Body`).
- `DiscoveredSkill`: representación en memoria obtenida durante el proceso de descubrimiento (`npx skills add <source> --copy -y --json` en directorio temporal). Almacena auditoría de seguridad provista por Snyk (`Snyk`), estado de instalación (`Status`), descripción extraída del frontmatter YAML de `SKILL.md` y manifiesto preparado para su persistencia.

---

## 2. Catálogo de Módulos Dockerfile (`internal/domain/catalog`)

Cada módulo implementa `dockerfile.ModuleSpec` y declara sus contratos de construcción y ejecución. Todo módulo seleccionable (ni `Always` ni `Internal`) declara además `Description`, la ayuda de una línea que el asistente muestra mientras el módulo está resaltado; `catalog.SelectableByCategory` la copia a cada `CategorizedEntry` junto con `ID` y `Label` (los servicios Compose seleccionables siguen la misma regla con `ServiceSpec.Description`).

| Módulo ID | Categoría | Propósito e Invariantes |
|---|---|---|
| `base` | Base | Requerido y siempre activo. Ubuntu 24.04, usuario `devuser` (UID/GID dinámico), sudo sin contraseña, utilidades esenciales (`curl`, `git`, `zsh`, `jq`, `lsof`). |
| `aliases` | Shell | Requerido y siempre activo directamente después de `base`. Inyecta `~/.devcontainer_aliases.sh`, `kill_port`, shims de agentes y cableado de `~/.alias.sh`. |
| `nodejs` | Lenguajes | Instalación de Node.js mediante gestor de versiones (fnm/nvm). Declara `NodeCurrentLink` (`~/.node-current`) en `ProvidesEnv` para procesos sin shell. |
| `python` | Lenguajes | Python 3, `uv`, `UV_SYSTEM_PYTHON=1`, `UV_BREAK_SYSTEM_PACKAGES=1` y permisos en rutas de `sysconfig.get_path`. Prohibido `VIRTUAL_ENV` global. |
| `golang` | Lenguajes | Toolchain Go descargado y verificado en `/usr/local/go`. Añade `/usr/local/go/bin` y `~/go/bin` al `ProvidesEnv`. |
| `java-temurin` | Lenguajes | Eclipse Temurin OpenJDK (una o varias versiones LTS). Incompatible con `java-openjdk`. |
| `java-openjdk` | Lenguajes | OpenJDK estándar de distribución con `--no-install-recommends` (headless). Incompatible con `java-temurin`. |
| `android-sdk` | Herramientas de desarrollo | Android SDK en `/opt/android-sdk` (`ANDROID_HOME`): cmdline-tools fijados, platform-tools (`adb`, `fastboot`), plataforma y build-tools del nivel de API elegido. Requiere `java-temurin` y se renderiza después del JDK. Sin emulador: los dispositivos se alcanzan con `adb connect`. |
| `bun` | Lenguajes | Runtime de JavaScript Bun instalado en `~/.bun/bin`, integrado en `ProvidesEnv`. |
| `pnpm` | Herramientas | Gestor de paquetes de Node.js. Requiere el módulo `nodejs`. |
| `yarn` | Herramientas | Gestor de paquetes clásico/moderno de Node.js. Requiere el módulo `nodejs`. Usa Corepack, que se instala desde npm porque Node 25 y posteriores ya no lo incluyen. |
| `sqlite` | Bases de Datos | Cliente de línea de comandos SQLite3 y librerías de desarrollo. |
| `dbclients` | Bases de Datos | Clientes de conexión de bases de datos (`psql`, `mongosh`, `valkey-cli`) para interactuar con servicios Compose. |
| `github-cli` | Herramientas | CLI oficial de GitHub (`gh`) y configuración de credenciales. |
| `ai-clis` | IA | Scripts de arranque para CLIs de asistencia de IA (`claude-code`, `opencode`, `codex-cli`, `copilot-cli`, `antigravity-cli`, `herdr`). |
| `capy-web` | IA | Servicio que muestra en un navegador las terminales, archivos y git del contenedor (puerto 7474, protegido por un token). Se instala en el primer arranque y vuelve en cada inicio. No declara volumen compartido: su estado describe las terminales de un solo contenedor. |
| `zellij` | Terminal | Multiplexor de terminal moderno en Rust instalado en `/usr/local/bin`. |
| `cloudflared` | Redes | Módulo de cliente Cloudflare Tunnel para accesos remotos y Zero Trust. |
| `cleanup` | Sistema | Módulo final siempre activo. Elimina cachés de apt, temporales de compilación y ajusta permisos finales. |
| `shell_init` | Sistema | Genera los enlaces de inicio de shell (`.zshrc`, `.bashrc`, `.zshenv`) asegurando la carga de variables y alias. |

### Fuentes de los Módulos

Dónde consultar la versión vigente de cada módulo y su fin de soporte. Las audita el subagente `module-version-auditor`.

- **Fija** (constante en el código) y **lista** (opciones que elige el usuario): quedan atrasadas si no se actualiza el código.
- **Flotante** (la última al construir la imagen o al ejecutar el script de instalación): basta con comprobar que la fuente siga activa.

Los módulos que solo instalan paquetes de Ubuntu (`c-cpp`, `ffmpeg`, `sqlite`, `valkey-client`) no aparecen: su versión depende de la imagen base. Al agregar un módulo o cambiar su origen, se actualiza su fila en el mismo cambio.

| Módulo | Versión | Fuente oficial | Notas |
|---|---|---|---|
| `base` | Fija: `UbuntuLTS` | https://endoflife.date/ubuntu | Cambiarla actualiza también los paquetes de Ubuntu (Python, GCC, CMake) y exige que cada repositorio apt de terceros publique el nuevo nombre en clave. |
| `base` (Zsh) | Flotante | https://github.com/ohmyzsh/ohmyzsh · https://github.com/romkatv/powerlevel10k · https://github.com/zsh-users | Se instala desde la rama principal, sin versión publicada. |
| `nodejs` | Lista; fnm y nvm flotantes | https://endoflife.date/nodejs · https://github.com/Schniz/fnm/releases · https://github.com/nvm-sh/nvm/releases | La opción `lts` cambia sola de versión mayor: hay que comprobar los módulos que dependen de Node.js. |
| `pnpm` | Flotante | https://github.com/pnpm/pnpm/releases | - |
| `yarn` | Flotante | https://github.com/yarnpkg/berry/releases · https://github.com/nodejs/corepack/releases | Depende de Corepack, que Node.js dejó de incluir desde la versión 25. |
| `bun` | Flotante | https://github.com/oven-sh/bun/releases | - |
| `python` | La de Ubuntu; uv flotante | https://endoflife.date/python · https://github.com/astral-sh/uv/releases | - |
| `go` | Flotante, con respaldo fijo: `DEFAULT_GO_VERSION` | https://endoflife.date/go · https://go.dev/doc/devel/release | El respaldo está en `golang_utils.sh`. |
| `rust` | Flotante | https://github.com/rust-lang/rust/releases | - |
| `php` | Flotante | https://endoflife.date/php · https://launchpad.net/~ondrej/+archive/ubuntu/php · https://github.com/composer/composer/releases | El paquete `php` instala la versión predeterminada del PPA, que puede ser anterior a la última de PHP. |
| `java-temurin` | Lista | https://endoflife.date/eclipse-temurin · https://adoptium.net/support/ | - |
| `java-openjdk` | Lista | https://packages.ubuntu.com/search?keywords=openjdk | Solo sirven las versiones que publica la versión de Ubuntu de `base`. |
| `android-sdk` | Fija: `androidCmdlineToolsBuild`; lista: nivel de API | https://developer.android.com/studio#command-line-tools-only · https://dl.google.com/android/repository/repository2-3.xml | Desde la API 37 el paquete lleva versión menor (`platforms;android-37.0`). Desde las build-tools 36, los comandos `d8` y `r8` necesitan Java 21. Desde cmdline-tools 23.0, `sdkmanager` es un script que llama a un binario solo para x86-64. En Linux, Google publica `adb` y las build-tools solo para x86-64. |
| `postgres-client` | Lista: `PostgresClientVersions` | https://endoflife.date/postgresql | Debe cubrir las versiones del servicio `postgres`; si falta una, `auto` instala el cliente de Ubuntu. |
| `mongo-client` | Fija: serie del repositorio apt; mongosh flotante | https://github.com/mongodb-js/mongosh/releases · https://endoflife.date/mongodb | - |
| `claude-code` | Flotante | https://github.com/anthropics/claude-code/releases | - |
| `opencode` | Flotante | https://github.com/anomalyco/opencode/releases | - |
| `codex-cli` | Flotante | https://github.com/openai/codex/releases | - |
| `copilot-cli` | Flotante | https://github.com/github/copilot-cli/releases | - |
| `antigravity-cli` | Flotante | https://antigravity.google/ | El instalador crea el comando `agy`. |
| `herdr` | Flotante | https://github.com/herdrdev/herdr/releases | - |
| `capy-web` | Flotante | https://github.com/Joacohbc/capy/releases | - |
| `skills` | Flotante | https://github.com/vercel-labs/skills | El workflow `skills-refs.yml` valida los repositorios de `skills.yml`. |
| `github-cli` | Flotante | https://github.com/cli/cli/releases | - |
| `zellij` | Flotante | https://github.com/zellij-org/zellij/releases | - |
| `chrome` | Flotante | https://launchpad.net/~xtradeb/+archive/ubuntu/apps · https://chromiumdash.appspot.com/releases?platform=Linux | Se elige Chromium y no Google Chrome, por ser de código abierto. El PPA no es oficial y puede seguir la versión *Extended Stable*, anterior a la estable pero con parches: antes de darla por atrasada, comparar con https://chromiumdash.appspot.com/releases?platform=Windows (canal Extended). |
| `dod` | Flotante | https://endoflife.date/docker-engine · https://docs.docker.com/engine/release-notes/ | - |
| `cloudflared` | Flotante | https://github.com/cloudflare/cloudflared/releases | - |

---

## 3. Catálogo de Servicios Compose (`compose.ServiceSpec`)

Servicios complementarios definidos en `docker-compose.yml`:

| Servicio ID | Imagen Base | Puertos Típicos | Volúmenes y Características |
|---|---|---|---|
| `devcontainer` | Construida localmente o GHCR | Ninguno por defecto (`22` interno para SSH) | Montaje del workspace en `/workspaces/<ws>`, volúmenes compartidos por módulo opt-in (`devcontainer-vol-<id>` en `/mnt/shared/<id>`) y red interna (`/28`). |
| `postgres` | `postgres:alpine` | `5432:5432` | Volumen de datos persistente `<workspace>-postgres-data`, montado en `/var/lib/postgresql/data` hasta la versión 17 y en `/var/lib/postgresql` desde la 18 (la imagen no arranca con la ruta anterior); variables `POSTGRES_USER` y `POSTGRES_PASSWORD`. |
| `valkey` | `valkey/valkey:alpine` | `6379:6379` | Cache en memoria con persistencia en `<workspace>-valkey-data`. Reemplaza a Redis y usa su mismo protocolo. |
| `mongo` | `mongo:latest` | `27017:27017` | Base de datos NoSQL con volumen persistente `<workspace>-mongo-data`. |
| `dind_engine` | `docker:dind` | Interno | Motor de Docker secundario para escenarios avanzados de Docker-in-Docker sin exponer el socket del host. |

### Fuentes de los Servicios

Todas las versiones son de tipo lista y corresponden a etiquetas de imágenes que cada proyecto publica en Docker Hub.

| Servicio | Fuente oficial | Notas |
|---|---|---|
| `postgres` | https://endoflife.date/postgresql · https://hub.docker.com/_/postgres | Desde la versión 18, la imagen exige montar el volumen en `/var/lib/postgresql`. Se actualiza junto con `postgres-client`. |
| `valkey` | https://endoflife.date/valkey · https://hub.docker.com/r/valkey/valkey | Reemplaza al servicio `redis`, sin migración automática (D42). Valkey no puede leer los datos de Redis 7.4 o posterior: https://valkey.io/topics/migration/ |
| `mongo` | https://endoflife.date/mongodb · https://hub.docker.com/_/mongo | MongoDB no publica versiones LTS: las etiquetas no deben decirlo. |

---

## 4. Perfiles y Temporización de Scripts (`CustomScript.When`)

Un perfil es una plantilla de proyecto: agrupa módulos, una imagen de partida opcional (`image`), scripts personalizados, servicios compose, volúmenes, volúmenes compartidos (`shared_volumes`), variables de entorno, puertos y habilidades, con el mismo significado que en `devcontainer.config.json`. El valor de `image` es el nombre de una definición de imagen o una referencia de registro de una imagen construida por la CLI. Un perfil con solo `image` deja el proyecto en `mode=image`; con `image` y `modules` el proyecto se construye derivado de esa imagen (ver D22).

### Imágenes Derivadas (`from`)

Una definición de imagen (`images/<name>/image.yml`) o un proyecto (`dockerfile.from` en `devcontainer.config.json`) puede partir de otra imagen en lugar de `ubuntu`:

- **Linaje**: si `from` es una definición, sus módulos se leen de las propias definiciones siguiendo su cadena `from` (los ciclos son un error); si es una referencia de registro, se leen de su etiqueta `dev.devcontainer-installer.modules`. Una imagen sin esa etiqueta no puede usarse como base.
- **Generación**: el Dockerfile comienza con `FROM <padre>`, reasigna el UID/GID de `devuser` si difieren de los del anfitrión, renderiza solo los módulos que el padre no tiene (más `cleanup`, que siempre se vuelve a renderizar) y emite el entorno completo (`ENV` y `~/.dc-env.sh`) de todo el linaje.
- **Etiqueta de módulos**: lista el linaje completo, de modo que una imagen derivada puede a su vez ser padre.
- **Disponibilidad del padre**: un padre definido debe estar construido (`image build <padre>`); una referencia de registro se descarga si falta. En ambos casos debe cumplir el contrato de imagen (D17).
- **Huella**: en proyectos derivados, el ID del contenido del padre alimenta la huella, por lo que reconstruir el padre con la misma etiqueta genera una nueva imagen de proyecto. La CLI incluye 12 perfiles planos integrados (`base`, `nodejs`, `bun`, `java-temurin`, `python`, `go`, `node-go`, `node-python`, `node-java-temurin`, `bun-go`, `bun-python`, `bun-java-temurin`), y permite a los usuarios definir perfiles propios en `~/.config/devcontainer-cli/profiles/<id>/` (siempre como directorio `<id>/profile.yml` acompañado de sus scripts `.sh`; los archivos planos `<id>.yml` y el directorio heredado `presets/` ya no se leen). Los perfiles, las definiciones de imagen y las habilidades de usuario se versionan juntos en el repositorio de configuración (ver D19).

Los scripts personalizados definidos por el usuario o provistos en sus perfiles se ejecutan en momentos precisos según su propiedad `When`:

| Momento (`when`) | Destino en Contenedor | Mecanismo de Ejecución |
|---|---|---|
| `build` | `/tmp/devcontainer-custom-scripts/` | Capa `RUN` en el Dockerfile como `devuser`. El directorio temporal se borra en la misma capa. |
| `start` | `~/post-script/start.d/90-<script>.sh` | Ejecutado por `entrypoint.sh` en orden lexicográfico una sola vez por vida de contenedor (protegido por archivo centinela `.done`). |
| `service` | `~/post-script/services.d/<script>.sh` | Ejecutado en segundo plano por `entrypoint.sh` en cada arranque del contenedor (sin centinela `.done`). |
| `manual` | `~/post-script/<script>.sh` | No se ejecuta automáticamente; queda disponible para ejecución manual por parte del usuario. |

Un módulo también puede declarar servicios con `ServiceFiles`: se copian a `~/post-script/services.d/` y siguen las reglas de `service`. Como los instaladores de `start.d` corren a la vez que los servicios, el script de un servicio instala él mismo lo que necesita.

**Contrato de entorno de scripts (D25)**: como `su -` arranca con un entorno vacío, el entrypoint antepone a los bloques de `start` y `service` las variables `DC_WORKSPACE_DIR` (directorio del proyecto, `/workspaces/<workspace>`), `DC_WORKSPACE` (su nombre) y `DC_SCRIPT_PHASE` (`start` o `service`); si no hay proyecto montado, la ruta y el nombre quedan vacíos. Un script `build` recibe solo `DC_SCRIPT_PHASE=build`, porque durante `docker build` no hay proyecto montado. Un script `manual` se ejecuta en la shell del usuario y no recibe ninguna. `domain.LintCustomScript` emite una advertencia (nunca un error) cuando un script `build` menciona `/workspaces` o `/workspace` (no bajo `$HOME`), `$WORKSPACE` o `$DC_WORKSPACE*` fuera de un comentario, en un solo aviso por script con todas las líneas; `MaterializeCustomScripts` la muestra antes de cada construcción de proyecto o de imagen.

### Composición de Múltiples Perfiles (`--profile a,b`)

En `mode=custom`, la bandera `--profile` acepta una lista de identificadores separados por comas que se fusionan en un único perfil efectivo antes de compilar la imagen local:

- **Unión de Módulos**: Se combinan los módulos de todos los perfiles preservando el orden de primera aparición y eliminando duplicados. Los conflictos entre módulos incompatibles (ej. `java-temurin` y `java-openjdk`) son detectados por el resolver del catálogo.
- **Concatenación de Scripts**: Los scripts personalizados se concatenan en el orden especificado. Si dos perfiles declaran scripts con el mismo nombre de archivo de destino en el directorio de construcción (`custom-<archivo>.sh`), el comando falla inmediatamente nombrando a ambos perfiles en conflicto.
- **Unión de Habilidades, Puertos, Volúmenes y Servicios**: Las habilidades de agente (`skills`), puertos publicados (`ports`), túneles SSH (`forward_ports`), volúmenes (`volumes`), volúmenes compartidos (`shared_volumes`) y servicios (`services`, por id; prevalecen las opciones del primer perfil) se combinan mediante unión deduplicada en orden de primera aparición.
- **Fusión de Entorno e Imagen**: Las variables `env` se fusionan; si dos perfiles asignan valores distintos a la misma variable, o declaran imágenes de partida distintas, la generación se rechaza con error explícito.
- **Validación de Modo de Habilidades**: Si dos o más perfiles especifican modos explícitos de instalación (`skills_mode`) que entren en contradicción (por ejemplo, `manual` y `auto`), la generación se rechaza con error explícito.
- **Invariante de Perfil Único para Descarga Remota**: `mode=profiles` y `devcontainer-cli container run --profile` únicamente admiten un único perfil remoto publicado (`[remote]`). Si se pasa una lista separada por comas a estos comandos, se genera un error descriptivo no interactivo. `container run` también acepta `--image <definición>` en lugar de `--profile` (son excluyentes, ver D27).

---

## 5. Máquina de Estados del Ciclo de Vida

```mermaid
stateDiagram-v2
    [*] --> Unconfigured: Directorio sin .dc_<workspace>
    Unconfigured --> Configured: generate / workspace init / workspace auto-init / agent create
    Configured --> Building: up / run (modo custom sin imagen)
    Configured --> Pulling: up / run (modo profiles)
    Configured --> Pulling: up (modo image, definición remote verificada)
    Unconfigured --> Running: run --image (definición construida o remote verificada)
    Building --> Running: docker compose up exitoso
    Pulling --> Running: docker compose up exitoso
    Running --> Stopped: stop / down
    Stopped --> Running: start / restart
    Running --> Destroyed: destroy (elimina .dc_<ws>, volúmenes y SSH)
    Stopped --> Destroyed: destroy
    Destroyed --> [*]
```

1. **Unconfigured**: No existe `.dc_<workspace>/`.
2. **Configured**: `devcontainer.config.json`, `docker-compose.yml` y `Dockerfile` han sido generados.
3. **Building / Pulling**: Resolución de imagen según modo (`custom` calcula huella digital SHA-256 y nombra la imagen por origen y contenido; `profiles` verifica variante remota). Tras compilar se recolectan las imágenes de proyecto que ya nadie referencia.
4. **Running**: El contenedor `<workspace>-devcontainer-ssh` se encuentra activo, el entrypoint completó sus etapas y el daemon OpenSSH escucha en el puerto 22 interno de su red Docker.
5. **Stopped**: Contenedores detenidos conservando volúmenes y configuración.
6. **Destroyed**: Eliminación total de contenedores, redes, volúmenes de datos, archivos en `.dc_<workspace>/` y desasociación de claves SSH y entradas en `known_hosts`. La imagen del proyecto se elimina si ningún otro proyecto la comparte.
