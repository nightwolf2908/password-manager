# Bóveda

Gestor local de contraseñas para la terminal, escrito en Go con tcell. Requiere Go 1.24 o superior.

## Ejecutar en Arch Linux

Desde el directorio del proyecto, descarga las dependencias y compila el ejecutable.

```sh
go mod tidy
go build -o boveda .
./boveda
```

La primera vez, crea y confirma un PIN de al menos seis dígitos. En cada inicio, introduce el PIN para desbloquear la bóveda. Si tu bóveda ya tenía PIN, usa el mismo. Si se abría automáticamente, la aplicación conserva las entradas al configurar el nuevo PIN. Guarda el PIN en un lugar seguro, ya que lo necesitarás para recuperar las claves de una copia de seguridad.

Después de desbloquearse, busca `~/Documentos/DatosPersonales.txt` y, como segunda ruta, `~/Documentos/DatosPersonales/Datos personales.txt`. Importa el primer archivo disponible como una nota llamada **Datos personales**, con el texto completo y sus saltos de línea. Si el nombre ya existe, añade un sufijo. Guarda la nota y la marca de importación juntas para evitar duplicados. Pulsa **Enter** sobre la nota y **m** para leerla.

Las acciones aparecen a la izquierda y tus claves a la derecha. Pulsa **n** para crear una entrada, escribe su nombre y pulsa **Enter**. Escribe la contraseña y pulsa **Enter** para guardar. Con **↑** y **↓** eliges una clave y con **Enter** la abres. En el detalle, **m** muestra u oculta la contraseña, **e** permite reemplazarla, **b** inicia el borrado y **Esc** vuelve a la lista. Confirma el borrado con **s** o cancélalo con **Esc**. Desde la lista, **q** sale.

## Almacenamiento

La bóveda se guarda en `~/.local/share/boveda/vault.bin` o en `$XDG_DATA_HOME/boveda/vault.bin` si esa variable contiene una ruta absoluta. Para hacer una copia de seguridad, cierra la aplicación y copia **vault.bin**. Si aún usas el formato que se abría automáticamente, conserva también **vault.key** con las copias de ese formato.

La aplicación cifra las entradas con AES-256-GCM. Deriva la llave del PIN mediante PBKDF2-HMAC-SHA256 con una sal aleatoria y 600 000 iteraciones. La importación deja el TXT original en su sitio.

## Pruebas

```sh
go test ./...
```
