# crocgodyl

crocgodyl — библиотека Go для обращения к Pterodactyl Panel: `NewClient` создаёт клиент Client API, а `NewApp` — клиент Application API. Минимальная версия — Go 1.24.0.

## Быстрый старт

Добавьте модуль в свой проект:

```sh
go get github.com/ruscalworld/crocgodyl
```

В примере `CROC_URL` — базовый URL вашей Panel, а `CROC_KEY` — ключ Client API с доступом к нужному серверу. Храните ключ вне исходного кода.

```go
package main

import (
    "fmt"
    "log"
    "os"

    "github.com/ruscalworld/crocgodyl"
)

func main() {
    client, err := crocgodyl.NewClient(os.Getenv("CROC_URL"), os.Getenv("CROC_KEY"))
    if err != nil {
        log.Fatal(err)
    }
    servers, err := client.GetServers()
    if err != nil {
        log.Fatal(err)
    }
    for _, server := range servers {
        fmt.Println(server.Identifier, server.Name)
    }
}
```

## Проверки

Из корня репозитория:

```sh
go test ./...
go test -race ./...
```

Для проверки гонок нужны платформа с поддержкой `-race`, включённый CGO и C-компилятор. Файловые тесты используют локальный HTTP-стенд, настоящие Panel и Wings им не нужны.

## Документация

- [Листинг и подписанные ссылки](docs/server-file-api.md).
- [Скачивание файла на локальный диск](docs/local-file-download.md).
