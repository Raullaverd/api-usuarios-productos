# API REST de usuarios y productos en Go

API REST construida en Go para una prueba técnica orientada a banca digital.
Gestiona usuarios y productos sobre MySQL, con autenticación JWT, middleware
de autorización, auditoría asíncrona con goroutines y despliegue completo
con Docker Compose.

## Cómo correrla

Requisito único: Docker Desktop.

```powershell
docker compose up --build -d
```

Eso levanta MySQL y la API. La API queda en `http://localhost:8080`.
Las tablas se crean solas desde `schema.sql` la primera vez.

Para apagarla:

```powershell
docker compose down
```

## Variables de entorno

Los secretos no van en el código: viven en el entorno.
Ver `.env.example`. En Docker Compose hay valores de práctica por defecto
para poder levantarla sin configurar nada; en un entorno real se cambian
sin tocar el código.

| Variable | Para qué |
|---|---|
| `DB_HOST` | Dirección de MySQL (`mysql` dentro de Docker) |
| `DB_PORT` | Puerto de MySQL |
| `DB_NAME` | Nombre de la base de datos |
| `DB_USER` | Usuario de MySQL |
| `DB_PASSWORD` | Clave de MySQL |
| `JWT_SECRET` | Secreto para firmar los JWT (mínimo 32 caracteres) |

## Rutas

Públicas:

| Método | Ruta | Qué hace |
|---|---|---|
| POST | `/auth/registro` | Crea un usuario. La clave se guarda con bcrypt |
| POST | `/auth/login` | Verifica credenciales y entrega un JWT Bearer de 1 hora |

Protegidas con `Authorization: Bearer <token>`:

| Método | Ruta | Qué hace |
|---|---|---|
| GET | `/usuarios?pagina=1&limite=20` | Lista usuarios paginados, sin claves ni huellas |
| GET | `/usuarios/{id}` | Muestra un usuario |
| PUT | `/usuarios/{id}` | Edita nombre y correo. La clave es opcional |
| DELETE | `/usuarios/{id}` | Borra un usuario. No permite borrarse a uno mismo |
| GET | `/productos?pagina=1&limite=20&buscar=teclado` | Lista productos paginados con filtro por nombre o SKU |
| POST | `/productos` | Crea un producto. SKU único |
| GET | `/productos/{id}` | Muestra un producto |
| PUT | `/productos/{id}` | Edita un producto |
| DELETE | `/productos/{id}` | Borra un producto |

Códigos usados: 200 bien, 201 creado, 204 borrado sin cuerpo,
400 datos inválidos, 401 sin identidad probada, 404 no existe,
409 conflicto (correo o SKU duplicado), 500 error interno sin detalle.

## Ejemplo rápido en PowerShell

```powershell
$registro = @{ nombre = "Raul Laverde"; email = "raul@ejemplo.com"; password = "claveSegura123" } | ConvertTo-Json
Invoke-RestMethod -Method Post -Uri http://localhost:8080/auth/registro -ContentType "application/json" -Body $registro

$login = @{ email = "raul@ejemplo.com"; password = "claveSegura123" } | ConvertTo-Json
$respuesta = Invoke-RestMethod -Method Post -Uri http://localhost:8080/auth/login -ContentType "application/json" -Body $login
$headers = @{ Authorization = "Bearer $($respuesta.token)" }

Invoke-RestMethod -Method Get -Uri http://localhost:8080/productos -Headers $headers
```

## Decisiones importantes

- **Precio en centavos como entero**, nunca en `float`, para evitar
  descuadres de dinero por decimales.
- **Consultas parametrizadas con `?`** en todo el SQL, para prevenir
  inyección SQL. Nunca se pega texto del cliente en una consulta.
- **bcrypt** para las contraseñas: se guarda la huella, nunca el texto.
  Ninguna respuesta incluye la clave ni la huella.
- **JWT firmado con vencimiento de 1 hora.** El login verifica la clave
  una vez y entrega el token; el middleware valida firma y vencimiento
  en cada petición y guarda el id del usuario en el contexto.
- **Login sin revelar qué falló:** correo inexistente y clave mala
  responden el mismo 401 con el mismo mensaje.
- **Auditoría asíncrona:** cada creación, edición, borrado y login deja
  un evento en un canal bufferizado de 100 espacios. Un pool de 3
  goroutines lo escribe en `audit_logs` sin frenar la respuesta.
  Si el canal se llena, se deja constancia en el log.
- **Paginación con `LIMIT` y `OFFSET`** y respuesta con `datos`,
  `pagina`, `limite` y `total`.
- **Apagado elegante:** al recibir Ctrl+C o la señal de Docker, el
  servidor deja de aceptar clientes, termina los que están adentro,
  los trabajadores de auditoría escriben las notas pendientes y recién
  ahí el proceso termina.
- **Docker en dos etapas:** la primera compila con Go, la segunda lleva
  solo el ejecutable en una imagen mínima, corriendo con usuario sin
  privilegios. MySQL tiene healthcheck y la API espera a que esté listo.

## Pruebas

```powershell
go test ./...
```

Cubren el middleware JWT (sin token, token inválido y token válido con
id en contexto) y el canal de auditoría.

## Uso de IA

Este proyecto se construyó con ayuda de un asistente de IA, pieza por
pieza, con explicación y prueba de cada parte antes de subirla a GitHub.
El historial de commits muestra el proceso. Las decisiones de diseño y
la verificación de cada comportamiento fueron revisadas por el autor.