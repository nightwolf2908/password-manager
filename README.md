# Bóveda

Bóveda es un gestor local de contraseñas para la terminal de Linux, escrito en Go con tcell. Desbloquea la bóveda con tu frase maestra y usa el teclado para crear, consultar, editar y borrar entradas. Las contraseñas permanecen ocultas hasta que eliges mostrarlas.

https://github.com/user-attachments/assets/3202538f-3ea5-46d2-9bf3-8f20cf4bc6f6

## Primeros pasos

Con Go 1.24 o superior, ejecuta estos comandos desde la raíz del proyecto.

```sh
go build -o pass .
./pass
```

Al iniciar por primera vez, crea y confirma una frase maestra de al menos 12 caracteres. Lo mejor es usar varias palabras elegidas al azar. En los siguientes inicios, usa esa frase para abrir la bóveda. **Si la olvidas, no hay forma de recuperar las entradas.**

Para guardar tu primera contraseña, pulsa **n**, escribe un nombre y pulsa **Enter**. Introduce la contraseña, o pulsa **Ctrl+G** para generar una, y pulsa **Enter** de nuevo para guardarla.

## Controles

| Pantalla | Tecla | Acción |
| --- | --- | --- |
| Lista | **↑** / **↓** | Seleccionar una entrada |
| Lista | **Enter** | Abrir la entrada seleccionada |
| Lista | **n** / **q** | Crear una entrada / salir |
| Lista | **c** | Cambiar la frase maestra |
| Contraseña | **Ctrl+G** | Generar una contraseña aleatoria |
| Contraseña generada | **↑** / **↓** | Cambiar la longitud (de 8 a 64) y generar otra |
| Detalle | **c** | Copiar la contraseña |
| Detalle | **m** | Mostrar u ocultar la contraseña |
| Detalle | **e** | Editar la contraseña |
| Detalle | **b** | Solicitar el borrado de la entrada |
| Confirmación de borrado | **s** / **Esc** | Borrar / cancelar |
| Detalle | **Esc** | Volver a la lista |

## Portapapeles

La contraseña copiada se borra del portapapeles a los 30 segundos o al salir de Bóveda, salvo que ya hayas copiado otra cosa.

En Wayland se usa `wl-clipboard`, y en X11, `xclip`. Si no están instalados, Bóveda le pide a la terminal que haga la copia (OSC 52). No todas las terminales lo admiten, y en ese caso el borrado no comprueba si copiaste otra cosa.

## Almacenamiento y copias de seguridad

Bóveda cifra las entradas con AES-256-GCM. Para derivar la clave de cifrado a partir de la frase maestra, utiliza PBKDF2-HMAC-SHA256 con una sal aleatoria y 600 000 iteraciones.

Por defecto, el archivo cifrado se guarda en `~/.local/share/boveda/vault.bin`. Si `XDG_DATA_HOME` contiene una ruta absoluta, se guarda en `$XDG_DATA_HOME/boveda/vault.bin`.

**Para hacer una copia de seguridad**, cierra la aplicación y copia `vault.bin`. Necesitarás la frase maestra que usabas al hacer la copia: cambiarla después no modifica las copias anteriores.

### Bóvedas de versiones anteriores

Si tu bóveda ya tenía PIN, escríbelo como frase maestra y cámbialo desde la lista con **c**. Si se abría automáticamente, al iniciar se te pedirá crear una frase maestra y se conservarán las entradas. Para las copias de seguridad de ese formato anterior, guarda juntos `vault.bin` y `vault.key`.

## Importación de notas

Después del desbloqueo, Bóveda busca el primer documento disponible en este orden.

1. `~/Documentos/DatosPersonales.txt`
2. `~/Documentos/DatosPersonales/Datos personales.txt`

Lo guarda como **Datos personales**, conserva los saltos de línea y añade un sufijo si el nombre ya está ocupado. La importación se realiza una sola vez y el archivo de texto original permanece en su ubicación.

## Pruebas

```sh
go test ./...
```

La suite incluye pruebas de la bóveda y de la interfaz de terminal. GitHub Actions las ejecuta en Linux.
