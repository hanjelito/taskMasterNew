# Taskmaster: manual de uso y pruebas para la defensa

Guía paso a paso para demostrar cada requisito del enunciado (`docs/en.subject.pdf`).
Cada prueba indica **qué hacer**, **qué se espera ver** y **qué requisito demuestra**.
Marca las casillas a medida que avances.

---

## 0. Preparación

### 0.1 Compilar

```sh
go build -o taskmaster ./cmd/taskmaster
```

### 0.2 Pruebas automáticas (antes de empezar)

```sh
go vet ./...
go test -race ./...
```

- [ ] Todo pasa. Incluye las pruebas de recarga, restart y concurrencia del servicio, y las del parser de comandos.

### 0.3 Configuración de la defensa

Guarda esto como `config/defense.yaml`. Cada programa sirve para una prueba concreta.
Los `sleep` tienen duraciones distintas (1001, 1002…) para poder localizarlos con `pgrep`.

```yaml
programs:
  # Varias instancias de un mismo programa (numprocs)
  web:
    cmd: "sleep 1001"
    numprocs: 3

  # No arranca al lanzar taskmaster (autostart: false)
  manual:
    cmd: "sleep 1002"
    autostart: false

  # Muere antes de starttime: BACKOFF y, tras agotar los reintentos, FATAL
  crasher:
    cmd: "sh -c 'sleep 0.2; exit 1'"
    starttime: 1
    startretries: 3

  # El binario no existe: FATAL inmediato
  badbin:
    cmd: "/no/such/binary"

  # Sale con un código esperado: EXITED, no se reinicia
  expected:
    cmd: "sh -c 'sleep 2; exit 3'"
    exitcodes: [0, 3]
    autorestart: unexpected

  # Sale con un código inesperado: se reinicia
  unexpected:
    cmd: "sh -c 'sleep 2; exit 4'"
    exitcodes: [0, 3]
    autorestart: unexpected

  # Siempre se reinicia, aunque salga bien
  always:
    cmd: "sh -c 'sleep 2; exit 0'"
    autorestart: always

  # Nunca se reinicia
  never:
    cmd: "sh -c 'sleep 2; exit 1'"
    autorestart: never

  # Se detiene con SIGINT y lo captura para salir limpio (stopsignal)
  graceful:
    cmd: "sh -c 'trap \"echo got INT; exit 0\" INT; while true; do sleep 1; done'"
    stopsignal: INT
    stdout: /tmp/tm_graceful.out

  # Ignora SIGTERM: tras stoptime se le envía SIGKILL
  stubborn:
    cmd: "sh -c 'trap \"\" TERM; while true; do sleep 1; done'"
    stoptime: 3

  # Lanza hijos propios: al pararlo deben morir todos (grupo de procesos)
  tree:
    cmd: "sh -c 'sleep 1003 & sleep 1003 & wait'"

  # Variables de entorno, directorio de trabajo y umask
  envtest:
    cmd: "sh -c 'echo \"$GREETING $WHO\"; pwd; umask; touch tm_umask_file; sleep 1004'"
    workingdir: /tmp
    umask: "077"
    env:
      GREETING: hola
      WHO: evaluador
    stdout: /tmp/tm_env.out

  # stdout y stderr a ficheros distintos
  outerr:
    cmd: "sh -c 'echo esto es stdout; echo esto es stderr >&2; sleep 1005'"
    stdout: /tmp/tm_outerr.out
    stderr: /tmp/tm_outerr.err

  # Mucha salida descartada (sin stdout/stderr = /dev/null)
  noisy:
    cmd: "yes taskmaster"
    autostart: false

  # Mucha salida redirigida a un fichero
  noisyfile:
    cmd: "sh -c 'while true; do seq 1 100000; sleep 1; done'"
    autostart: false
    stdout: /tmp/tm_noisy.out
```

Limpia los ficheros de pruebas anteriores:

```sh
rm -f /tmp/tm_* taskmaster.log
```

### 0.4 Dos terminales

- **Terminal A:** taskmaster y su shell.
- **Terminal B:** ver el log, matar procesos y enviar señales.

En la terminal B deja el log a la vista durante toda la defensa:

```sh
tail -f taskmaster.log
```

> El log se escribe en `taskmaster.log`, en el directorio desde el que lanzas taskmaster.

### Valores por defecto (por si los preguntan)

| Opción | Por defecto |
|---|---|
| `numprocs` | 1 |
| `autostart` | true |
| `autorestart` | unexpected |
| `exitcodes` | [0] |
| `starttime` | 1 s |
| `startretries` | 3 |
| `stopsignal` | TERM (acepta `TERM`, `SIGTERM` o `term`) |
| `stoptime` | 10 s |
| `umask` | 022 |
| `stdout` / `stderr` | sin definir = descartado (`/dev/null`) |
| `env`, `workingdir` | heredados de taskmaster |

---

## 1. Arranque y shell de control

### 1.1 Lanzar taskmaster

Terminal A:

```sh
./taskmaster config/defense.yaml
```

- [ ] Aparece `taskmaster control shell. Type "help" for the list of commands.` y el prompt `taskmaster>`.
- [ ] taskmaster se queda en primer plano (requisito: *"remain in the foreground"*).
- [ ] En el log aparecen `config loaded from config/defense.yaml (15 program(s))`, una línea `starting (autostart)` por programa y `taskmaster started with config: …`.

### 1.2 Ayuda y comandos

```
taskmaster> help
```

- [ ] Lista `status`, `start`, `stop`, `restart`, `reload`, `help`, `quit` y `exit`.

```
taskmaster> foo
```

- [ ] Responde `*** unknown command: foo (type "help")` y la shell sigue funcionando.

### 1.3 Edición de línea, historial y autocompletado

Requisito: *"line editing, history… completion would also be nice"*.

- [ ] **Edición:** escribe `statu`, muévete con ← → y corrige; también funcionan Ctrl-A y Ctrl-E (inicio y fin de línea).
- [ ] **Historial:** con ↑ y ↓ recuperas los comandos anteriores.
- [ ] **Historial persistente:** al salir y volver a entrar, ↑ sigue mostrando los comandos anteriores (se guardan en `~/.taskmaster_history`).
- [ ] **Autocompletado de comandos:** `sta` + Tab propone `start` y `status`.
- [ ] **Autocompletado de programas:** `start ma` + Tab completa `manual`; `stop ` + Tab lista todos los programas y `all`.
- [ ] **Ctrl-C** borra la línea actual pero **no** cierra taskmaster.

---

## 2. Comando `status`

Requisito: *"See the status of all the programs described in the config file"*.

```
taskmaster> status
```

- [ ] Aparecen **todos** los programas de la configuración, también los que no se han arrancado (`manual`, `noisy` y `noisyfile` en `STOPPED`).
- [ ] Cada instancia sale en su propia línea: `web-0`, `web-1`, `web-2`.
- [ ] Los procesos vivos muestran `RUNNING  pid N, uptime Xs`.
- [ ] Los que terminaron muestran `EXITED` o `FATAL` con su `exit code` y `retries`.

Filtrar:

```
taskmaster> status web
taskmaster> status web-1 manual
taskmaster> status nope
```

- [ ] Solo se muestran los programas o instancias pedidos.
- [ ] Con `nope` aparece `*** nope: no such program`.

**Precisión del estado** (requisito: *"know at all times if these processes are alive or dead"*). En la terminal B:

```sh
pgrep -fl "sleep 1001"
```

- [ ] Los 3 PIDs coinciden con los de `status web`.

---

## 3. start / stop / restart

### 3.1 start

```
taskmaster> start manual
taskmaster> status manual
```

- [ ] Responde `manual: started` y pasa a `RUNNING` cuando transcurre `starttime` (1 s).
- [ ] En el log aparecen `manual: start requested (1 instance(s))` y `manual-0: started, pid=N`.

```
taskmaster> start manual
```

- [ ] Responde `manual: program already running`.

```
taskmaster> start nope
```

- [ ] Responde `nope: program not found`.

### 3.2 stop

```
taskmaster> stop manual
taskmaster> status manual
```

- [ ] Responde `manual: stopped` y el estado es `STOPPED`.
- [ ] En el log aparecen `manual: stop requested` y `manual-0: stopped`.
- [ ] `pgrep -fl "sleep 1002"` en la terminal B no devuelve nada.

```
taskmaster> stop manual
```

- [ ] Responde `manual: program not running`.

### 3.3 restart

```
taskmaster> status web
taskmaster> restart web
taskmaster> status web
```

- [ ] Las 3 instancias tienen PIDs **nuevos** y vuelven a `RUNNING`.
- [ ] Repítelo varias veces seguidas: nunca debe quedar ninguna instancia sin arrancar.

### 3.4 Varios programas y `all`

```
taskmaster> stop web manual
taskmaster> start all
taskmaster> status
```

- [ ] `stop` y `start` aceptan varios nombres a la vez.
- [ ] `start all` arranca todo lo que estaba parado; para los que ya corrían avisa `program already running`.

---

## 4. Opciones de configuración (una prueba por requisito)

Relanza taskmaster con la configuración limpia antes de esta sección (`quit` y vuelve a ejecutarlo) para que los contadores empiecen de cero.

### 4.1 Comando de lanzamiento (`cmd`)

- [ ] `web` corre `sleep 1001`: `ps -o pid,args -p <pid>` lo confirma.
- [ ] Los comandos con comillas funcionan: `graceful`, `stubborn` y `tree` usan `sh -c '...'` con comillas anidadas y arrancan bien.

### 4.2 Número de procesos (`numprocs`)

- [ ] `web` tiene exactamente 3 instancias y `pgrep -c -f "sleep 1001"` devuelve `3`.

### 4.3 Arranque al lanzar (`autostart`)

- [ ] `manual`, `noisy` y `noisyfile` están en `STOPPED` nada más arrancar; el resto se ha lanzado.

### 4.4 Política de reinicio (`autorestart`) y códigos esperados (`exitcodes`)

Espera unos 5 segundos y ejecuta `status`:

| Programa | Qué hace | Esperado |
|---|---|---|
| `expected` | sale con 3; `exitcodes: [0, 3]` | `EXITED exit code 3`: no se reinicia, porque el código es esperado |
| `unexpected` | sale con 4; `exitcodes: [0, 3]` | se reinicia cada ~2 s (PID cambiante) |
| `always` | sale con 0 | se reinicia cada ~2 s aunque salga bien |
| `never` | sale con 1 | `FATAL exit code 1`: no se reinicia |

- [ ] En el log, `expected-0: exited (expected) code=3`.
- [ ] En el log, `unexpected-0: died unexpectedly code=4` seguido de `restarting (attempt 1/3)`.
- [ ] En el log, `always-0: exited (expected) code=0` seguido de `restarting`.
- [ ] `never` no tiene ninguna línea `restarting`.

> `unexpected` y `always` se reinician indefinidamente: como sobreviven a `starttime`, cada vez se consideran "arrancados con éxito" y el contador de reintentos vuelve a 0. Por eso el log siempre dice `attempt 1/3` y nunca llegan a `FATAL`. Es el mismo comportamiento que supervisor.

Para parar el ruido en el log:

```
taskmaster> stop unexpected always
```

### 4.5 Tiempo para considerarse arrancado (`starttime`) y reintentos (`startretries`)

`crasher` muere a los 0,2 s, antes de que pase su `starttime` de 1 s.

- [ ] En el log: `died unexpectedly code=1`, seguido de `restarting (attempt 1/3)`, `2/3` y `3/3`.
- [ ] La espera entre intentos crece (1 s, 2 s, 3 s…; máximo 10 s) y durante la espera `status` muestra `BACKOFF`.
- [ ] Al final aparece `crasher-0: exceeded startretries (3), giving up` y el estado `FATAL exit code 1, retries 3`.

`badbin` apunta a un binario que no existe:

- [ ] Queda en `FATAL` al instante y en el log aparece `badbin-0: failed to start: … no such file or directory`.

Volver a intentarlo a mano:

```
taskmaster> start crasher
```

- [ ] Vuelve a hacer el ciclo completo de reintentos.

### 4.6 Señal de parada (`stopsignal`)

```
taskmaster> stop graceful
```

```sh
cat /tmp/tm_graceful.out
```

- [ ] El fichero contiene `got INT`: recibió SIGINT, no SIGTERM, y salió de forma limpia.

### 4.7 Tiempo de espera antes de matar (`stoptime`)

`stubborn` ignora SIGTERM y tiene `stoptime: 3`.

```
taskmaster> stop stubborn
```

- [ ] El comando tarda unos 3 segundos en volver.
- [ ] En el log aparece `stubborn-0: did not stop within stoptime, killing`.
- [ ] Luego `stubborn: stopped`, y `pgrep -f "trap"` no devuelve nada.

### 4.8 Parada de todo el árbol de procesos

```sh
pgrep -fl "sleep 1003"     # 2 procesos
```

```
taskmaster> stop tree
```

```sh
pgrep -fl "sleep 1003"     # nada
```

- [ ] Los hijos lanzados por `sh` también mueren, porque la señal se envía a todo el grupo de procesos.

### 4.9 Redirección de stdout/stderr y descarte

```sh
cat /tmp/tm_outerr.out     # esto es stdout
cat /tmp/tm_outerr.err     # esto es stderr
```

- [ ] Cada salida va a su fichero.
- [ ] Al reiniciar el programa (`restart outerr`) se **añade** al fichero, no se sobrescribe.

**Descarte** (sin `stdout`/`stderr`):

```
taskmaster> start noisy
```

- [ ] `noisy` (`yes`) corre en `RUNNING` y su salida no aparece en la shell ni en ningún fichero.
- [ ] La shell sigue respondiendo con normalidad (`status`).

```
taskmaster> stop noisy
```

### 4.10 Variables de entorno, directorio de trabajo y umask

```sh
cat /tmp/tm_env.out
ls -l /tmp/tm_umask_file
```

- [ ] **Entorno:** la primera línea es `hola evaluador`.
- [ ] **Directorio de trabajo:** la segunda es `/tmp` (en macOS, `/private/tmp`), y `tm_umask_file` se ha creado allí.
- [ ] **Umask:** la tercera es `0077`, y el fichero tiene permisos `-rw-------`.

Comprobar que el umask de taskmaster no cambia: un programa sin `umask` sigue usando 022 (por ejemplo, añade uno que haga `umask` y verás `0022`).

---

## 5. Procesos que mueren o se matan a mano

Requisito de la defensa: *"manually killing supervised processes"*.

### 5.1 Matar un proceso supervisado

```
taskmaster> status web
```

En la terminal B (usa un PID de `web`):

```sh
kill -9 <pid de web-1>
```

```
taskmaster> status web
```

- [ ] `web-1` tiene un PID **nuevo** y vuelve a `RUNNING`; las otras dos instancias no cambian.
- [ ] En el log: `web-1: died unexpectedly code=-1 signal=killed`, seguido de `restarting (attempt 1/3)`.

Prueba también con `kill -TERM` y `kill -INT`:

- [ ] Se reinicia igual, porque el código de salida no está en `exitcodes`.

### 5.2 Matar una instancia de un programa con `autorestart: never`

```
taskmaster> start manual          # se reinicia por defecto (unexpected)
```

- [ ] Tras `kill -9`, `manual` se reinicia.
- [ ] Un programa con `autorestart: never` (por ejemplo `never`) no se reinicia y queda en `FATAL`.

### 5.3 Mucha salida

Requisito de la defensa: *"launching processes that generate lots of output"*.

```
taskmaster> start noisyfile
```

```sh
ls -lh /tmp/tm_noisy.out    # crece cada segundo
```

- [ ] El fichero crece sin parar y taskmaster responde con normalidad.

```
taskmaster> stop noisyfile
```

- [ ] Se para en el momento. Después, `rm /tmp/tm_noisy.out`.

---

## 6. Recarga de la configuración

Requisito: *"reloadable while taskmaster is running, by sending a SIGHUP… must NOT de-spawn processes that haven't been changed"*.

### 6.1 Anota los PIDs actuales

```
taskmaster> status web
taskmaster> status manual
```

### 6.2 Edita `config/defense.yaml`

1. **Cambiar** un programa: en `manual`, cambia `sleep 1002` por `sleep 1012`.
2. **Eliminar** un programa: borra el bloque `badbin`.
3. **Añadir** uno nuevo:
   ```yaml
     newone:
       cmd: "sleep 1006"
   ```
4. **No toques** `web`.

### 6.3 Recarga con SIGHUP (terminal B)

```sh
kill -HUP $(pgrep -f "taskmaster config/defense.yaml")
```

```
taskmaster> status
```

- [ ] `web-0`, `web-1` y `web-2` mantienen **exactamente los mismos PIDs**: no se tocan.
- [ ] `badbin` ya no aparece.
- [ ] `newone` aparece en `RUNNING`.
- [ ] `manual` se ha detenido, porque ha cambiado; sigue en `STOPPED` por tener `autostart: false`. Con `start manual`, ahora corre `sleep 1012`.
- [ ] En el log: `SIGHUP received, reloading config`, `badbin: stopping (removed or changed in config)`, `manual: stopping (…)`, `config loaded from …` y `newone: starting (autostart)`.

### 6.4 Recarga desde la shell

Cambia algo más (por ejemplo `numprocs` de `web` a 2) y ejecuta:

```
taskmaster> reload
```

- [ ] Responde `config reloaded`.
- [ ] `web` se reinicia, porque ha cambiado, y ahora tiene 2 instancias.

### 6.5 Configuración inválida durante la recarga

Pon `stopsignal: FOO` en cualquier programa y ejecuta:

```
taskmaster> reload
```

- [ ] Responde `*** reload failed: invalid configuration: program "…": unknown stopsignal "FOO" (valid: HUP, INT, QUIT, KILL, USR1, USR2, TERM)`.
- [ ] Ningún proceso cambia: `status` muestra los mismos PIDs.
- [ ] Con SIGHUP, el mismo error queda en el log como `reload failed: …`.

Otros valores que deben rechazarse: `autorestart: sometimes`, `numprocs: 0`, `cmd: ""`, `umask: "999"`, `exitcodes: [300]` y un YAML mal formado.

Deshaz el error antes de seguir.

### 6.6 Configuración inválida al arrancar

```sh
./taskmaster config/no-existe.yaml
```

- [ ] Muestra `failed to load config: open …: no such file or directory` y sale con código 1.

```sh
./taskmaster
```

- [ ] Muestra `usage: taskmaster <config.yaml>`.

---

## 7. Logging

Requisito: *"logs events to a local file (when a program is started, stopped, restarted, when it dies unexpectedly, when the configuration is reloaded…)"*.

Revisa `taskmaster.log` y comprueba que hay una línea para cada evento:

| Evento | Línea en el log |
|---|---|
| Programa arrancado | `[INFO] … web-0: started, pid=N` |
| Arranque pedido | `[INFO] … manual: start requested (1 instance(s))` |
| Parada pedida | `[INFO] … manual: stop requested` |
| Programa detenido | `[INFO] … manual-0: stopped` |
| Reinicio automático | `[INFO] … crasher-0: restarting (attempt 1/3)` |
| Muerte inesperada | `[ERROR] … web-1: died unexpectedly code=-1 signal=killed` |
| Salida esperada | `[INFO] … expected-0: exited (expected) code=3` |
| Reintentos agotados | `[ERROR] … crasher-0: exceeded startretries (3), giving up` |
| Fallo al lanzar | `[ERROR] … badbin-0: failed to start: …` |
| Parada forzada | `[INFO] … stubborn-0: did not stop within stoptime, killing` |
| Recarga | `[INFO] … SIGHUP received, reloading config` y `config loaded from …` |
| Recarga fallida | `[ERROR] … reload failed: …` |
| Apagado | `[INFO] … shutting down: stopping all programs` |

- [ ] Todos los eventos aparecen, con fecha y hora.

---

## 8. Detener taskmaster

Requisito: *"Stop the main program"*.

### 8.1 Desde la shell

```
taskmaster> quit
```

- [ ] taskmaster termina; si algún programa ignora la señal (`stubborn`), la salida tarda hasta su `stoptime`.
- [ ] En el log: `shutting down: stopping all programs` y un `…: stopped` por cada instancia.
- [ ] **No queda ningún proceso vivo:**
  ```sh
  pgrep -fl "sleep 10" ; pgrep -fl "yes taskmaster" ; pgrep -fl trap
  ```

`exit` y **Ctrl-D** hacen lo mismo:

- [ ] Compruébalo.

### 8.2 Con señales desde fuera

Relanza taskmaster y, en la terminal B:

```sh
kill -TERM $(pgrep -f "taskmaster config/defense.yaml")
```

- [ ] La shell se cierra, todos los programas se detienen y en el log aparece `terminated received`.
- [ ] Lo mismo con `kill -INT` (en el log, `interrupt received`).
- [ ] Al terminar, la terminal queda en buen estado: se ve lo que escribes y el prompt normal.

---

## 9. Pruebas de robustez (por si el evaluador improvisa)

- [ ] **Comandos rápidos seguidos:** ejecuta `restart web` varias veces mientras envías `kill -HUP` desde la terminal B. Todo sigue consistente y `status` coincide con `pgrep`.
- [ ] **Supervisión durante una parada larga:** lanza `stop stubborn`, que tarda 3 s. Mientras espera, mata `web-0` con `kill -9` desde la terminal B. Cuando vuelva el prompt, `status web` muestra `web-0` con un PID nuevo: el reinicio automático no se bloquea por la parada.
- [ ] **Matar todas las instancias a la vez:** `pkill -9 -f "sleep 1001"`. Las 3 vuelven con PIDs nuevos.
- [ ] **Recargar sin cambios:** `reload` sin tocar el fichero. Ningún PID cambia.
- [ ] **Programa que no existe en `restart`:** `restart nope` responde `nope: program not found`.

---

## 10. Comportamientos conocidos (para explicarlos si preguntan)

- **`STOPPING` no se muestra:** mientras se espera `stoptime`, `status` sigue mostrando `RUNNING` hasta que el proceso termina.
- **Salidas antes de `starttime`:** se aplica la política `autorestart` normal. Un programa con `autorestart: never`, o que sale con un código esperado antes de `starttime`, no se reintenta. supervisor, en cambio, siempre lo considera un arranque fallido y lo reintenta.
- **Fallo al lanzar (`exec`):** si el binario no existe o no se puede ejecutar, se marca `FATAL` directamente, sin agotar `startretries`.
- **Nietos huérfanos tras `kill -9` al proceso principal:** si se mata con `kill -9` el `sh` de un `sh -c '...'` (y no a través de taskmaster), sus hijos quedan huérfanos. Una parada hecha por taskmaster (`stop`, `restart`, `quit`, `reload`) sí mata todo el grupo.
- **Comandos:** `cmd` sigue las reglas de comillas de una shell POSIX, pero no expande variables, comodines ni tuberías. Para eso, usa `sh -c '...'`.
