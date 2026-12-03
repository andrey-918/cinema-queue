# Этап 1: Сборка приложения
FROM golang:1.22-alpine AS builder
WORKDIR /app
# Копируем файлы зависимостей
COPY go.mod go.sum ./
RUN go mod download
# Копируем весь исходный код
COPY . .
# Собираем бинарник (указываем папку cmd, так как main.go скорее всего там)
RUN go build -o main ./cmd/...

# Этап 2: Запуск (используем легкий образ)
FROM alpine:latest
WORKDIR /app
# Копируем собранный бинарник из первого этапа
COPY --from=builder /app/main .
# Копируем папку static (если там лежат картинки и стили)
COPY --from=builder /app/static ./static
# Открываем порт (стандартный для Go)
EXPOSE 8080
# Запускаем
CMD ["./main"]