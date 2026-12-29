# Manual Práctico de Casos de Uso

Este manual proporciona una guía directa, exhaustiva y orientada a la práctica para operar `devcontainer-cli`. Está dividido en dos secciones complementarias: **Desarrolladores Humanos** (flujos interactivos, editores locales, bases de datos y redes) y **Agentes Autónomos de IA** (ejecución desatendida, aislamiento de procesos, auto-descubrimiento y entornos temporales).

---

## Filosofía Operativa

`devcontainer-cli` desacopla el código fuente de las herramientas requeridas para compilarlo y ejecutarlo. El principio rector es:
1. **La máquina física (*host*) permanece inmaculada**: no se instalan runtimes, compiladores ni bases de datos en el sistema operativo local.
2. **El contenedor es desechable y reproducible**: cualquier miembro del equipo o agente de IA puede recrear el entorno exacto en segundos.
3. **El workspace es soberano**: el repositorio se monta en `/workspaces/<workspace>`, garantizando que el trabajo persista tras reiniciar o destruir el contenedor.

---

# PARTE I: Casos de Uso para Desarrolladores Humanos

---

### Caso 1.1: Inicio Interactivo de un Nuevo Proyecto desde Cero

**Escenario**: Necesita comenzar un proyecto nuevo (ej. backend en Node.js con TypeScript, pnpm y utilidades de Git) sin configurar herramientas locales.

**Paso a paso**:
1. Cree y entre al directorio de su proyecto:
   ```bash
   mkdir api-pagos && cd api-pagos
   ```
2. Ejecute el asistente interactivo:
   ```bash
   devcontainer-cli workspace init
   ```
3. El asistente le guiará a través de las opciones. Cada paso indica su sección y su progreso (`Step N of M`), explica en una línea qué decide la respuesta y, en las listas, describe la opción resaltada; `esc` vuelve al paso anterior:
   - **Modo**: Seleccione `custom` (para personalizar módulos a medida).
   - **Módulos Dockerfile**: Marque `nodejs`, `pnpm` y `github-cli`.
   - **Servicios Compose**: Seleccione ninguno o añada una base de datos si la requiere.
   - **Habilidades de Agente**: Responda `no` si solo trabajará usted.
   - **Revisión**: El último paso resume todas las respuestas. Confirme para generar, elija una respuesta para editarla o cancele. Nada se escribe antes de confirmar.
4. Una vez confirmada la revisión, la CLI generará la carpeta oculta `.dc_api-pagos/` con el Dockerfile y compose.
5. Inicie el entorno:
   ```bash
   devcontainer-cli workspace up
   ```
6. Conéctese a la terminal interactiva:
   ```bash
   devcontainer-cli access shell
   ```

---

### Caso 1.2: Arranque Instantáneo con Perfiles Precompilados (`--profile`)

**Escenario**: Desea iniciar un entorno para Python o Go de inmediato sin esperar a que Docker compile capas localmente.

**Paso a paso**:
1. Ubíquese en el directorio de su proyecto:
   ```bash
   cd mi-servicio-python
   ```
2. Genere el entorno apuntando al perfil precompilado de GitHub Container Registry:
   ```bash
   devcontainer-cli workspace init --profile python
   ```
   *(Variantes disponibles: `nodejs`, `bun`, `python`, `go`, `java-temurin`, `node-go`, `node-python`, `node-java-temurin`, `bun-go`, `bun-python`, `bun-java-temurin`)*.
3. Inicie el contenedor (descargará la imagen precompilada en segundos sin compilar Dockerfile):
   ```bash
   devcontainer-cli workspace up
   ```
   *(En modo interactivo, `workspace init` ofrece este paso y el siguiente al terminar la descarga: pregunta si ejecutar `up` y luego ofrece SSH efímero, SSH con creación de clave, shell o ninguno.)*
4. Acceda por SSH o shell:
   ```bash
   devcontainer-cli access ssh
   ```

---

### Caso 1.3: Desarrollo Fullstack con Bases de Datos (`postgres`, `valkey`, `mongo`)

**Escenario**: Su aplicación requiere PostgreSQL y Valkey locales para desarrollo. Desea que los datos persistan y poder consultar la base de datos tanto desde el contenedor como desde el anfitrión con herramientas gráficas (DBeaver, TablePlus).

**Paso a paso**:
1. Genere el devcontainer incluyendo los servicios deseados y los clientes de consola:
   ```bash
   devcontainer-cli workspace init --modules nodejs,pnpm,postgres-client,valkey-client --services postgres,valkey
   devcontainer-cli workspace up
   ```
2. **Conexión desde el código dentro del contenedor**:
   - Host de PostgreSQL: `postgres` (resuelto internamente por la red privada de Docker, **nunca** `localhost`).
   - Puerto: `5432` | Usuario: `devuser` | Contraseña: `devpass` | Base de datos: `devdb`.
   - Host de Valkey: `valkey` | Puerto: `6379`.
3. **Consulta interactiva desde la terminal del contenedor**:
   ```bash
   devcontainer-cli access shell -- psql -h postgres -U devuser -d devdb
   devcontainer-cli access shell -- valkey-cli -h valkey ping
   ```
4. **Conexión desde el Host (DBeaver, TablePlus, Navicat)**:
   - Dado que los puertos están publicados en el host, configure la conexión en su cliente local apuntando a:
     - Host: `127.0.0.1` | Puerto: `5432` | Usuario: `devuser` | Contraseña: `devpass`.
5. **Persistencia de Datos**:
   - Los datos se almacenan en volúmenes Docker independientes (`<workspace>-postgres-data` y `<workspace>-valkey-data`). Un `devcontainer-cli workspace down` o reinicio conserva toda su información intacta.

---

### Caso 1.4: Acceso al Contenedor: SSH Efímero, SSH Persistente y Shell Directa

**Escenario**: Desea conectarse al contenedor para desarrollar interactivamente con VS Code Remote, ejecutar comandos rápidos desde la terminal o trabajar con multiplexación de sesiones vía Zellij.

#### Comparativa de Métodos de Acceso

| Método | Comando | Mecanismo | Modifica `~/.ssh/` en Host | Caso de Uso Ideal |
|---|---|---|---|---|
| **SSH Efímero (por defecto)** | `devcontainer-cli access ssh` | OpenSSH (puerto 22 interno) | **No** (`--ephemeral=true` por defecto; conecta directo a IP sin dejar rastro) | Tareas puntuales por SSH, scripts, automatizaciones o cuando no desea alterar su configuración SSH local. |
| **SSH Persistente** | `devcontainer-cli access ssh --setup` | OpenSSH (puerto 22 interno) | **Sí** (registra bloque `Host` en `devcontainer-cli.config`) | Desarrollo interactivo diario, editores gráficos (VS Code Remote - SSH), alias corto `ssh <workspace>`. |
| **Shell Directa** | `devcontainer-cli access shell` | `docker exec` | **No** (interactúa vía socket de Docker) | Entrada rápida a la terminal, pipes y redirecciones limpias (`-T`), acceso a BD auxiliares (`-c`). |

---

#### 1. Modo SSH Efímero (por defecto)
Conéctese directamente sin tocar su archivo de configuración SSH ni registrar alias:
```bash
devcontainer-cli access ssh
```
*La CLI resuelve la IP del contenedor y utiliza la clave privada gestionada (`-i ~/.config/devcontainer-cli/ssh/id_devcontainer`) para abrir la sesión OpenSSH en el puerto 22 interno, garantizando **cero polución** en sus archivos de configuración locales.*

---

#### 2. Modo SSH Persistente y VS Code Remote - SSH (`--setup` / `--ephemeral=false`)
1. Registre el alias permanente y ejecute la conexión:
   ```bash
   devcontainer-cli access ssh --setup
   # o bien:
   devcontainer-cli access ssh --ephemeral=false
   ```
   *La CLI genera automáticamente las claves SSH en `~/.config/devcontainer-cli/ssh/`, inyecta la clave pública en el contenedor y crea el bloque de conexión permanente en `~/.ssh/devcontainer-cli.config`.*
2. **Conexión desde VS Code**:
   - Abra VS Code en su máquina anfitriona.
   - Presione `F1` (o `Cmd+Shift+P` / `Ctrl+Shift+P`) y elija: **Remote-SSH: Connect to Host...**.
   - Seleccione el alias con el nombre de su proyecto (ej. `mi-proyecto`).
   - VS Code abrirá una ventana remota ejecutándose dentro del contenedor, con extensiones y terminal integradas.
3. **Conexión directa desde cualquier terminal**:
   ```bash
   ssh mi-proyecto
   ```
*(Más detalles sobre red, claves, modo guardado/efímero, `forward` y `route` en [`NETWORKING.md`](NETWORKING.md)).*

---

#### 3. Modo Shell Directa (`devcontainer-cli access shell`)
Entrada inmediata sin necesidad de claves SSH ni daemon sshd:
```bash
# Terminal interactiva Zsh
devcontainer-cli access shell

# Terminal Bash explícita
devcontainer-cli access shell -- bash

# Acceso a contenedores secundarios del stack (ej. Postgres)
devcontainer-cli access shell -c mi-proyecto-postgres

# Comandos no interactivos o pipes limpios (sin caracteres de control TTY)
devcontainer-cli access shell -T -- uname -a
```

---

#### 4. Multiplexación de Terminal con Zellij
Si prefiere trabajar 100% en consola, inicie una sesión multiplexada dentro del contenedor:
```bash
devcontainer-cli access shell -- zellij
```
*Puede dividir paneles, crear pestañas y desacoplarse (`Ctrl+o`, luego `d`) sin perder los procesos en ejecución.*

---

### Caso 1.5: Reenvío de Puertos y Túneles Inversos (`access forward`)

**Escenario A (Forward directo)**: Desea probar una aplicación web iniciada dentro del contenedor en el puerto `3000` navegando desde el browser de su máquina anfitriona.
```bash
# Escucha en 127.0.0.1:3000 de su máquina física y reenvía hacia el puerto 3000 del contenedor
devcontainer-cli access forward 3000
```

**Escenario B (Túnel Inverso - Host hacia Contenedor)**: Su contenedor necesita consumir un servicio que ya está corriendo en su máquina anfitriona (por ejemplo, una base de datos local en el host en el puerto `5432` o un mock API en el puerto `8080`).
```bash
# Abre el puerto 5432 en el loopback del contenedor y reenvía las peticiones hacia su máquina física
devcontainer-cli access forward reverse:5432
```
*Dentro del contenedor, su aplicación podrá conectarse directamente a `localhost:5432` para alcanzar el servicio de su host.*

---

### Caso 1.6: Desarrollo Remoto en Servidores LAN (`via`)

**Escenario**: El código y Docker residen en un servidor local (Raspberry Pi, Intel NUC, Home Server) accesible por SSH (`usuario@servidor-lan`), y usted desea programar desde su laptop sin instalar `devcontainer-cli` en el servidor.

**Paso a paso**:
1. Desde su laptop, registre y conéctese al contenedor remoto a través del salto SSH:
   ```bash
   devcontainer-cli access ssh via usuario@servidor-lan <workspace>-devcontainer-ssh --setup
   ```
2. La CLI utilizará la conexión SSH existente hacia el servidor como túnel de control (`DOCKER_HOST=ssh://...`), configurará la clave pública en el contenedor remoto y registrará el alias de conexión local.
3. Su clave privada **nunca abandona su laptop**.
4. Conéctese directamente en cualquier momento con:
   ```bash
   ssh <workspace>-devcontainer-ssh
   ```
5. Para reenviar puertos del contenedor remoto hacia su laptop sin modificar `~/.ssh/config`, utilice:
   ```bash
   devcontainer-cli access forward via usuario@servidor-lan <workspace>-devcontainer-ssh 3000
   ```

---

### Caso 1.7: Acceso Privado Global con Cloudflare Zero Trust (WARP)

**Escenario**: Desea programar desde una cafetería o viaje conectándose a su devcontainer hogareño/oficina sin abrir puertos en el router ni configurar DDNS.

**Paso a paso**:
1. Genere el devcontainer con el módulo `cloudflared`:
   ```bash
   devcontainer-cli workspace init --modules cloudflared
   devcontainer-cli workspace up
   ```
2. Inicie el túnel dentro del contenedor con su token de conector obtenido en el panel de Cloudflare Zero Trust:
   ```bash
   devcontainer-cli access shell -- cloudflared tunnel run --token <SU_TOKEN>
   ```
3. En el panel de Cloudflare Zero Trust (**Networks** -> **Tunnels** -> **Private Network**), agregue la subred que figura en su `.env` (ej. `172.25.0.0/28`).
4. Encienda la aplicación Cloudflare WARP en su laptop o móvil.
5. Conéctese por SSH directamente a la IP fija del contenedor (`DEVCONTAINER_IP` del `.env`):
   ```bash
   ssh devuser@172.25.0.14
   ```
*(Consulte [`.docs/cloudflare-tunnel.md`](.docs/cloudflare-tunnel.md) y [`UTILITIES.md`](UTILITIES.md) para detalles avanzados y la documentación oficial de Cloudflare).*

---

### Caso 1.8: Personalización de Alias y Credenciales Compartidas

**Escenario**: Desea que todos sus contenedores compartan sus inicios de sesión (GitHub CLI, Claude Code, OpenAI) y sus alias de terminal preferidos sin tener que reconfigurarlos en cada proyecto.

**Paso a paso**:
1. **Sembrar inicios de sesión desde su máquina anfitriona**:
   ```bash
   devcontainer-cli volume sync
   ```
   *Copia de forma segura las sesiones de `~/.config/gh`, `~/.claude`, etc., hacia sus volúmenes reutilizables por módulo (`devcontainer-vol-<id>`). Al activar dichos volúmenes con `--shared-volumes` (o en el asistente), los contenedores arrancan ya autenticados.*
2. **Definir alias de terminal globales**:
   ```bash
   devcontainer-cli config alias set gs "git status -sb"
   devcontainer-cli config alias set dcu "devcontainer-cli workspace up"
   devcontainer-cli volume sync aliases
   ```
   *Los alias se guardan en el volumen `devcontainer-vol-aliases` y se aplican inmediatamente en la próxima shell de los contenedores que monten `aliases` sin necesidad de recompilar imágenes. `sync` siempre reescribe el `alias.sh` del volumen con los alias de `config alias`.*

---

### Caso 1.9: Higiene y Limpieza del Sistema (`system clean` / `workspace destroy`)

**Escenario**: Ha terminado un proyecto o desea liberar espacio en disco eliminando recursos Docker huérfanos.

**Paso a paso**:
1. **Destruir el proyecto actual**:
   ```bash
   devcontainer-cli workspace destroy
   ```
   *Detiene el stack, remueve volúmenes asociados, borra la carpeta `.dc_<workspace>/`, limpia el bloque en `~/.ssh/devcontainer-cli.config`, olvida la clave de host en `known_hosts` y elimina la imagen del proyecto si ningún otro proyecto la comparte.*
2. **Limpiar bloques SSH obsoletos de proyectos ya eliminados**:
   ```bash
   devcontainer-cli system clean ssh -y
   ```
3. **Limpieza integral del sistema Docker gestionado**:
   ```bash
   devcontainer-cli system clean all
   ```
   *Las imágenes nombradas (`devcontainer-cli-img/*`) se conservan: en modo interactivo se pregunta aparte si también deben eliminarse, y `--yes` por sí solo nunca las borra.*
4. **Inspeccionar y podar la caché de compilación**: las imágenes se compilan en el builder propio `devcontainer-cli`, cuya caché no se libera con `docker builder prune`:
   ```bash
   devcontainer-cli system builder status
   devcontainer-cli system clean build-cache --dry-run
   devcontainer-cli system clean build-cache --yes
   ```
   *`system clean all` también la incluye. Las compilaciones derivadas de imágenes locales y las de hosts remotos usan el builder `default` de Docker y no se podan aquí.*
5. **Tras actualizar la CLI**: si `workspace up` advierte que esta versión genera una imagen distinta, regenere y recompile sin preguntas:
   ```bash
   devcontainer-cli workspace init --no-interactive --build
   ```

---

### Caso 1.10: Composición de Perfiles (Lenguaje Base + Perfil Personal de Herramientas)

**Escenario**: Dispone de un perfil personal con herramientas y scripts propios (por ejemplo, `my-ai-tools` con utilidades de SQLite, scripts de inicialización y habilidades de agente) y desea reutilizarlo sobre cualquier perfil de lenguaje (`python`, `nodejs` o `go`) sin duplicar definiciones de perfiles.

**Paso a paso**:
1. Cree su perfil personal de complementos en `~/.config/devcontainer-cli/profiles/my-ai-tools/`:
   - `profile.yml`:
     ```yaml
     id: my-ai-tools
     label: Mis Herramientas de IA
     modules:
       - sqlite
     scripts:
       - file: setup-tools.sh
         when: build
     skills:
       - agent-browser
     ports:
       - "8080:80"
     services:
       - postgres
     volumes:
       - ai-cache:/home/devuser/.cache
     env:
       APP_ENV: development
     ```
   - Coloque el script `setup-tools.sh` en el mismo directorio.
   - Elija la fase según lo que el script necesita: `build` para instalar herramientas en la imagen (no hay proyecto montado), `start` para escribir configuración dentro del proyecto (use `$DC_WORKSPACE_DIR`), `service` para procesos que deben quedar en ejecución y `manual` para tareas interactivas. Hay un ejemplo validado de cada fase en `skills/devcontainer-cli/examples/`, y el contrato completo en `skills/devcontainer-cli/references/script-contract.md`.
   - Un perfil también puede partir de una imagen en lugar de módulos (`image: android`, el nombre de una definición de imagen o una referencia de registro); en ese caso no declare `modules`.
2. Combine el perfil del lenguaje con su perfil de complementos pasando una lista separada por comas:
   ```bash
   devcontainer-cli agent create --profile python,my-ai-tools
   ```
   O mediante el comando directo:
   ```bash
   devcontainer-cli workspace init --profile python,my-ai-tools
   ```
3. El entorno resultante fusiona automáticamente:
   - **Módulos**: `github-cli`, `python`, `sqlite` (orden de primera aparición, sin duplicados).
   - **Scripts**: Ejecuta el script `setup-tools.sh` en la fase de construcción.
   - **Habilidades y Puertos**: Registra la habilidad `agent-browser` y publica el puerto `8080:80`.
   - **Servicios, Volúmenes y Entorno**: Agrega PostgreSQL, monta `ai-cache` y define `APP_ENV`. Las banderas explícitas (`--services`, `--volumes`) prevalecen sobre el perfil.

**Historial y reutilización**: `~/.config/devcontainer-cli/` es un repositorio git que versiona `profiles/`, `images/` y `skills/` (ver D19). Cada `profile create|copy|remove`, `image create|remove` y `skill add|remove` deja un commit; los cambios hechos a mano se registran con git estándar:
```bash
git -C ~/.config/devcontainer-cli log --oneline
git -C ~/.config/devcontainer-cli add profiles/my-ai-tools && git -C ~/.config/devcontainer-cli commit -m "feat(profile): tune my-ai-tools"
```
Para llevar el kit a otra máquina, agregue un remoto y haga `push`/`pull` manualmente; la CLI nunca publica nada por su cuenta. `config.json`, `images.json`, `router_state.json` y `ssh/` quedan siempre fuera del repositorio.

### Caso 1.11: Descubrimiento e Incorporación de Habilidades de Agente (`skill add <source>`)

**Escenario**: Desea inspeccionar un repositorio de habilidades de agente (por ejemplo `anthropics/skills` o una URL Git) e incorporar habilidades seleccionadas en su catálogo de usuario (`~/.config/devcontainer-cli/skills/`) sin declarar manifiestos manualmente.

**Requisitos previos**:
- Node.js >= 22.20 instalado en la máquina anfitriona.
- Acceso a `npx` en el entorno local.

> [!NOTE]
> La telemetría de Skills CLI se mantiene habilitada intencionalmente durante el descubrimiento, ya que `DISABLE_TELEMETRY` también desactiva el servicio de auditoría de seguridad provisto por Snyk (`[snyk: <rating>]`) que la CLI muestra al seleccionar habilidades.

**Modo Interactivo (con multiselección y auditoría de seguridad)**:
```bash
# Descubrir e interactuar con el selector múltiple
devcontainer-cli skill add anthropics/skills
```
*Si el repositorio contiene una única habilidad, se guardará directamente sin requerir confirmación interactiva. Si contiene múltiples habilidades, se presentará un selector con nombre, descripción corta y calificación de seguridad Snyk.*

**Modo No Interactivo / Automatizado**:
```bash
# Incorporar todas las habilidades descubiertas
devcontainer-cli skill add anthropics/skills --all

# Incorporar únicamente habilidades específicas
devcontainer-cli skill add anthropics/skills --pick pdf,pptx

# Forzar sobreescritura si ya existen habilidades previas con el mismo identificador
devcontainer-cli skill add anthropics/skills --all --force
```

**Modo Manual (compatibilidad con scripts existentes)**:
```bash
devcontainer-cli skill add mi-habilidad --ref owner/repo --label "Mi Habilidad"
```

---

### Caso 1.12: Contenedor Desechable sin Proyecto (`devcontainer-cli container run`)

**Escenario**: Desea iniciar un entorno de pruebas o experimentación rápido a partir de una imagen preconstruida o de una de sus definiciones de imagen, sin inicializar un repositorio, sin generar archivos `.dc_<workspace>/` ni depender de un workspace en disco.

**Paso a paso**:
1. Inicie un contenedor desechable interactivo o no interactivo:
   ```bash
   devcontainer-cli container run --profile nodejs --ports 8080:80
   ```
2. Conéctese mediante una shell o configure acceso SSH directo:
   ```bash
   devcontainer-cli access shell -c dc-nodejs
   ```
3. Una vez finalizadas las pruebas, detenga o elimine el contenedor individual o limpie contenedores inactivos:
   ```bash
   devcontainer-cli container destroy dc-nodejs
   # o limpiar múltiples contenedores gestionados sin uso:
   devcontainer-cli system clean containers
   ```

*También puede partir de una de sus definiciones de imagen con `--image` (excluyente con `--profile`). Una definición `build` debe construirse antes; una `remote` se descarga y se verifica contra el contrato de imagen al ejecutarla. `--registry` solo aplica a `--profile`. Un contenedor `dc-<name>` existente solo se reutiliza si lo inició el mismo origen, de modo que `--profile nodejs` e `--image nodejs` no comparten contenedor:*
```bash
devcontainer-cli image build android
devcontainer-cli container run --image android --no-interactive   # contenedor dc-android
```

---

### Caso 1.13: Imagen Compartible Derivada y Perfil sobre Ella (`image create --from`)

**Escenario**: Desea una imagen reutilizable con la base más el SDK de Android y `adb`, y un perfil para proyectos Android con Node.js que parta de ella.

**Paso a paso**:
1. Cree y construya la imagen base y la derivada (la derivada solo instala lo que falta):
   ```bash
   devcontainer-cli image create base
   devcontainer-cli image build base
   devcontainer-cli image create android --from base --modules android-sdk
   devcontainer-cli image build android
   ```
2. Defina el perfil en `~/.config/devcontainer-cli/profiles/android-app/profile.yml`:
   ```yaml
   id: android-app
   image: android
   modules:
     - nodejs
   env:
     GRADLE_OPTS: -Xmx2g
   ```
3. Genere el proyecto; su imagen se construye `FROM devcontainer-cli-img/android:latest` añadiendo solo Node.js:
   ```bash
   devcontainer-cli workspace init --profile android-app --no-interactive --build
   ```
*Si reconstruye `android`, la siguiente generación del proyecto produce una imagen nueva y la anterior se recolecta cuando nadie la usa. Con solo `image` (sin `modules`) el proyecto usa la imagen tal cual en `mode=image`.*

4. Para usar la imagen tal cual en un proyecto, sin perfil ni compilación, elija el modo `image` en el asistente de `workspace init` (aparece cuando existe alguna definición) y luego la definición; o, sin asistente:
   ```bash
   devcontainer-cli workspace init --mode image --image android --no-interactive
   ```
   *Si la definición es `build` y nunca se construyó, el comando falla indicando `devcontainer-cli image build android`.*

---

### Caso 1.14: Acceso Privado Remoto con Tailscale en el Host

**Escenario**: Desea acceder desde su laptop o dispositivo móvil a un devcontainer que corre en un servidor anfitrión conectado a su *tailnet* de Tailscale (SSH, VS Code Remote - SSH, aplicaciones web en *Secure Context* o APIs privadas), sin modificar el contenedor ni abrir puertos en `0.0.0.0`.

**Paso a paso**:
1. **Instale Tailscale en el servidor anfitrión** (consulte <https://tailscale.com/docs/install/linux>):
   ```bash
   curl -fsSL https://tailscale.com/install.sh | sh
   sudo tailscale up
   ```
2. **Conecte por SSH desde su laptop (`via`)**:
   ```bash
   devcontainer-cli access ssh via <usuario>@<ip-o-magicdns-tailscale> <workspace>-devcontainer-ssh --setup
   ssh <workspace>-devcontainer-ssh
   ```
3. **Publique puertos web según su cliente**:
   - **Escritorio / Laptop** (mantiene `localhost` como *Secure Context* nativo):
     ```bash
     devcontainer-cli access forward 3000 --alias <workspace>-devcontainer-ssh
     ```
     Luego abra `http://localhost:3000` (alternativamente: `devcontainer-cli access forward 3000` en el host y `ssh -L 3000:127.0.0.1:3000 <usuario>@<ip-o-magicdns-tailscale>` desde el cliente).
   - **Móvil / PWA con HTTPS automático (`tailscale serve`)** (documentación oficial: <https://tailscale.com/kb/1312/serve>):
     ```bash
     devcontainer-cli access forward 3000
     # En otra terminal del servidor anfitrión:
     sudo tailscale serve --bg 3000
     ```
     *(En Vite 6+, añada el dominio `*.ts.net` en `server.allowedHosts` dentro de `vite.config.ts`).*
   - **APIs / servicios sin frontend TLS** (enlazando únicamente a su IP Tailscale `100.x.y.z`, nunca `0.0.0.0`):
     ```bash
     devcontainer-cli access forward <ip_tailscale>:8000:8000
     ```
4. **Alternativa sin instalar Tailscale en el host (Contenedor Gateway + `access network connect`)**: si prefiere aislar Tailscale en un único contenedor `tailscale/tailscale` configurado como *Subnet Router* (`TS_ROUTES`, `/dev/net/tun` y `NET_ADMIN`), conéctelo a la red interna de cada proyecto y acceda por su `DEVCONTAINER_IP` (`.dc_<workspace>/build/.env`):
   ```bash
   devcontainer-cli access network connect tailscale-gateway
   ssh devuser@172.25.0.14
   # Al apagar/destruir el proyecto:
   devcontainer-cli access network disconnect tailscale-gateway
   ```

*(Consulte [`.docs/tailscale.md`](.docs/tailscale.md) para automatización con `--forward-ports`, túneles inversos `reverse:` hacia la tailnet y la configuración completa del contenedor gateway).*

---

# PARTE II: Casos de Uso para Agentes Autónomos de IA

---

#### Invariantes Críticos para Agentes
Los agentes de IA que operan en proyectos bajo `devcontainer-cli` deben observar estas cuatro reglas fundamentales:
1. **Nunca tocar Docker directamente**: Queda terminantemente prohibido invocar `docker`, `docker compose` o `docker exec` desnudos. Toda interacción se realiza a través de `devcontainer-cli agent <verbo>`.
2. **Ejecución obligatoria como usuario regular (`devuser`)**: La fachada `agent exec` fuerza la ejecución como `devuser`, evitando que se creen archivos propiedad de `root` en el checkout del host.
3. **Cero prompts interactivos**: Los comandos del grupo `agent` tienen desactivada la interacción. Si falta un parámetro, fallan ruidosamente de inmediato en lugar de bloquear el proceso.
4. **Modo Efímero por Defecto en SSH y Puertos**: Las operaciones `access ssh` y `agent forward` activan `--ephemeral=true` por defecto, conectando directamente por IP y clave privada sin crear bloques `Host` ni modificar `~/.ssh/config` ni `~/.ssh/devcontainer-cli.config`, garantizando cero polución en el host.

---

### Caso 2.1: Aprovisionamiento Autónomo y Desatendido (`agent create`)

**Escenario**: El agente necesita preparar un entorno completo para un proyecto sin intervención humana.

**Comando**:
```bash
devcontainer-cli agent create --profile node-python --services postgres
```

**Comportamiento**:
- Genera la configuración `.dc_<workspace>/`.
- Resuelve dependencias y compila o descarga la imagen sin solicitar confirmaciones.
- Levanta el stack completo (`docker compose up`).
- Si la operación tiene éxito, el entorno queda listo para ejecutar comandos inmediatamente.

---

### Caso 2.2: Orientación y Auto-Inspección de Contexto (`inspect context`)

**Escenario**: Antes de ejecutar compilaciones, pruebas o migraciones, el agente debe saber con precisión matemática qué versiones de herramientas, rutas y credenciales existen en el contenedor.

**Paso a paso**:
1. El agente consulta el contexto dinámico en formato JSON:
   ```bash
   devcontainer-cli inspect context --json
   ```
2. La salida entrega un inventario estructurado:
   - Versión exacta de Node.js, Python, Go, etc.
   - Rutas activas en `PATH`.
   - Servicios de base de datos alcanzables y sus puertos internos.
   - Workspace montado.
3. El agente lee el documento de orientación en el contenedor:
   ```bash
   devcontainer-cli agent exec -- cat ~/CONTEXT.md
   ```

---

### Caso 2.3: Ejecución de Compilaciones y Pruebas (`agent exec`)

**Escenario**: El agente debe ejecutar la suite de pruebas unitarias o de integración del proyecto de forma aislada.

**Comando estándar**:
```bash
devcontainer-cli agent exec -- pnpm test
```
*`agent exec` sitúa la ejecución por defecto en el directorio del workspace (`/workspaces/<workspace>`); `--workdir=false` la desactiva y con `-c` queda desactivada.*

**Comandos encadenados o con variables de entorno**:
```bash
devcontainer-cli agent exec -- bash -lc 'uv pip install -e . && pytest -v'
```

**Ventajas operativas**:
- Si el comando falla, el código de salida devuelto refleja exactamente el estado de la prueba.
- Los archivos generados (como reportes de cobertura o binarios) quedan con permisos del usuario anfitrión.

---

### Caso 2.4: Aprovisionamiento de Habilidades con Alcance de Proyecto (`skill install`)

**Escenario**: El agente requiere herramientas o guías especializadas provistas por el ecosistema de Skills (ej. `agent-browser`, `impeccable`), pero no debe contaminar los volúmenes compartidos del usuario.

**Comando**:
```bash
devcontainer-cli skill install agent-browser
```

**Mecanismo**:
- La CLI levanta un contenedor efímero con montaje del workspace.
- Ejecuta `npx skills add` dentro del directorio del repositorio.
- Las habilidades quedan registradas exclusivamente para este proyecto (`<workspace>/.agents/skills/`), sin alterar otros repositorios.

---

### Caso 2.5: Sesión SSH y Reenvío de Puertos Efímeros (`access ssh` / `agent forward`)

**Escenario**: El agente requiere abrir una sesión SSH desatendida para herramientas que dependen de SSH, o necesita exponer un puerto web (ej. `8080`) para que una herramienta externa en el host (Playwright, Chrome DevTools) interactúe con la aplicación.

**Comandos**:
```bash
# Sesión SSH desatendida efímera ejecutando un comando (cero polución en ~/.ssh/config)
devcontainer-cli access ssh --no-interactive -- go version

# Reenvío de puerto directo a 127.0.0.1:8080 en el host
devcontainer-cli agent forward 8080

# Túnel inverso efímero: permite al contenedor acceder al puerto 5432 del host
devcontainer-cli agent forward reverse:5432
```

**Propiedades Clave**:
- `--ephemeral=true` por defecto: la conexión se realiza directamente a la IP del contenedor con la clave privada, sin tocar `~/.ssh/config` ni `~/.ssh/devcontainer-cli.config`.
- Al finalizar el proceso del agente, no queda ningún alias o clave huérfana en la máquina del usuario.
- El reenvío a `127.0.0.1` asegura la navegación en un *Secure Context* local sin problemas de APIs Web bloqueadas.

---

### Caso 2.6: Entornos Desechables y Temporales (`agent run`)

**Escenario**: El agente necesita clonar una librería externa, reproducir un fallo o ejecutar un script potencialmente riesgoso sin afectar ningún proyecto del usuario.

**Comando**:
```bash
devcontainer-cli agent run --profile python --name scratch
# o, desde una definición de imagen propia:
devcontainer-cli agent run --image android --name scratch
```

**Comportamiento**:
- Se descarga o utiliza la imagen del perfil indicado. Con `--image`, una definición `build` debe estar construida (`devcontainer-cli image build <name>`) y una `remote` se descarga y se verifica contra el contrato de imagen. `--profile` e `--image` son excluyentes.
- Se levanta un contenedor temporal aislado con un tiempo de vida efímero.
- Al concluir la prueba, se invoca:
   ```bash
   devcontainer-cli agent destroy --container scratch --yes
   ```
   *Todo rastro del entorno temporal, contenedores e imágenes huérfanas se elimina por completo.*

---

### Caso 2.7: Limpieza y Cierre de Tarea (`agent destroy`)

**Escenario**: Al concluir un pipeline o sprint de trabajo autónomo, el agente debe liberar memoria RAM y almacenamiento.

**Comando**:
```bash
devcontainer-cli agent destroy --yes
```
- Detiene los contenedores del proyecto.
- Elimina la red y volúmenes temporales.
- Elimina la imagen Docker local específica construida para este proyecto si ya no se requiere.
