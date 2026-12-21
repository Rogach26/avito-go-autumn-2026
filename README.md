# TripGo — лабораторная работа 5

Сервис для создания, получения и завершения поездок, сохранения координат и
получения маршрута по HTTP и gRPC. Данные хранятся в PostgreSQL, миграции
выполняются Goose, а транспортные типы генерируются из OpenAPI и protobuf.
Фоновый worker pool запрашивает координаты через gRPC Push Service.
HTTP-реализация Push-гейтвея удалена. Завершение поездки публикуется в Kafka,
а команды на создание поездок принимаются из Kafka

## HTTP API

| Метод | Путь | Назначение |
|---|---|---|
| `POST` | `/api/v1/trips` | создать поездку |
| `GET` | `/api/v1/trips/{tripId}` | получить поездку |
| `POST` | `/api/v1/trips/{tripId}/finish` | завершить поездку |
| `POST` | `/api/v1/trips/{tripId}/positions` | сохранить координату |
| `GET` | `/api/v1/trips/{tripId}/positions` | получить маршрут |
| `GET` | `/health` | проверить процесс без обращения к БД |
| `GET` | `/ready` | проверить доступность PostgreSQL |

Контракт находится в `contracts/openapi/trip-service.openapi.yaml`. Ошибки API
возвращаются в `application/problem+json`; внутренние ошибки и stack trace не
попадают в ответ клиенту

## gRPC API

Сервис `tripgo.trip.v1.TripService` слушает `GRPC_ADDR` и предоставляет те же
сценарии над теми же usecase:

| Метод | Назначение |
|---|---|
| `CreateTrip` | создать поездку |
| `GetTrip` | получить поездку |
| `FinishTrip` | завершить поездку |
| `AddPosition` | сохранить координату |
| `ListPositions` | получить маршрут |

Контракт находится в `contracts/proto/trip/v1/trip_service.proto`

| Доменная ошибка | gRPC-код |
|---|---|
| ошибка валидации | `INVALID_ARGUMENT` |
| `ErrTripNotFound` | `NOT_FOUND` |
| `ErrTripCompleted` | `FAILED_PRECONDITION` |
| `ErrDriverBusy` | `ALREADY_EXISTS` |
| прочая ошибка | `INTERNAL` |

Маппинг ошибок собран в одном месте gRPC-слоя. Включены health check и
reflection

## Требования

- Go версии, указанной в `go.mod`
- Docker
- GNU Make и `tripgoctl`
- `protoc` для генерации protobuf (`sudo apt install protobuf-compiler` в Ubuntu/WSL)
- `golangci-lint` v2
- `curl`, `jq`, `psql` и `grpcurl` для ручной проверки

На Windows команды выполняются внутри WSL2 с включённой интеграцией Docker
Desktop. Makefile использует `/bin/bash`

## Запуск

Из корня репозитория:

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect

go mod download
make generate
make migrate
make run
```

`tripgoctl environment start` записывает в `.env` адреса компонентов, включая
брокер Kafka. Makefile загружает `.env.example`, затем переопределяет значения
из `.env`

HTTP доступен по адресу `http://localhost:8080`, gRPC — `localhost:9091`

## Docker

Образ собирается из корня репозитория:

```bash
docker build -f deploy/Dockerfile -t trip-service:local .
```

PostgreSQL, observability, Push Service и Redpanda поднимаются через `tripgoctl`,
миграции применяются командой `make migrate`. Контейнер запускается с сетью
хоста, чтобы адрес `localhost` из метаданных брокера был доступен и в контейнере.
В Docker Desktop 4.34 и новее включите **Enable host networking** в
**Settings → Resources → Network**. Порты HTTP и gRPC должны быть свободны

```bash
tripgoctl environment start
make migrate

docker run --rm -d \
  --name trip-service \
  --network host \
  --env-file .env.example \
  --env-file .env \
  trip-service:local

curl -i http://localhost:8080/ready
docker stop --timeout 15 trip-service
```

Итоговый образ построен на `scratch` и запускается от пользователя
`65532:65532`

## Команды

| Команда | Назначение |
|---|---|
| `make generate` | сгенерировать OpenAPI, protobuf-код и моки |
| `make migrate` | применить новые миграции |
| `make migrate-down` | откатить последнюю миграцию |
| `make migrate-status` | показать состояние миграций |
| `make run` | запустить сервис |
| `make build` | собрать все пакеты |
| `make test` | дважды запустить unit-тесты с race detector и вывести покрытие domain/usecase |
| `make test-integration` | запустить интеграционные тесты PostgreSQL и Kafka |
| `make lint` | запустить `golangci-lint` |

`make generate` запускает `protoc` для контрактов Trip Service и Push Service.
Go-код сгенерирован с `protoc 34.1`. Версии `protoc-gen-go` и
`protoc-gen-go-grpc` закреплены в `go.mod`, Makefile передаёт пути к ним
через `go tool -n`

## Архитектура

- `internal/domain/trip` — бизнес-модель, инварианты и доменные ошибки
- `internal/model` — пассивные DTO между слоями
- `internal/usecase` — сценарии поездок и координат
- `internal/http/trip` — HTTP-обработчики поездок
- `internal/http/position` — HTTP-обработчики координат
- `internal/http/domainerror` — единое преобразование ошибок в API Problem
- `internal/grpc/trip` — gRPC-обработчики, конвертация и маппинг ошибок
- `internal/repository/trip` — SQL и преобразование данных PostgreSQL
- `internal/repository/processedcommand` — inbox обработанных Kafka-команд
- `internal/worker/positions` — scanner, ограниченная очередь и worker pool
- `internal/gateway/push` — gRPC-клиент Push Service
- `internal/producer/tripevents` — публикация событий о завершении поездки
- `internal/consumer/tripcommands` — обработка команд и отправка в DLQ
- `internal/infra` — пул, транзакции, Kafka, OpenTelemetry, retry, лимитер и кеш
- `internal/container` — создание и связывание зависимостей
- `cmd/trip-service` — конфигурация и жизненный цикл процесса

Зависимости направлены к бизнес-логике: domain не знает о HTTP, PostgreSQL и
OpenTelemetry. Интерфейсы зависимостей объявлены на стороне потребителя,
потому что потребитель определяет необходимый ему контракт. Контракты usecase
и HTTP-обработчиков находятся в `contract.go`

`api.*` — транспортные типы OpenAPI, `tripv1.*` — сгенерированные protobuf-типы,
`model.*` — межслойные DTO, а `domain.Trip` — модель с бизнес-правилами. HTTP,
gRPC и Kafka consumer вызывают общие usecase. `container` создаёт конкретные
реализации и связывает их, а `main` управляет запуском и остановкой процесса

## Тесты

```bash
make test

tripgoctl environment start
make migrate
make test-integration

make lint
```

Domain проверяется table-driven тестами без моков. Usecase и HTTP-обработчики
проверяются unit-тестами с `gomock`. Repository, выборка устаревших поездок и
rollback транзакции проверяются на PostgreSQL из `tripgoctl`; Kafka consumer
интеграционно проверяется на брокере из окружения. Эти тесты помечены
`//go:build integration`, используют уникальные данные и удаляют их после
выполнения. gRPC-обработчики проверяют успешные ответы и маппинг ошибок,
producer — ключ, заголовки и тело события, consumer — обычную, повторную и
битую команды. `make test` выводит покрытие domain/usecase, которое должно быть
не ниже 50%. Worker pool проверяется с управляемым ticker, задержки и TTL —
с виртуальным временем `testing/synctest`. Утечки горутин проверяет `goleak`.

## Наблюдаемость

Сервис пишет структурированные JSON-логи с `trace_id` и `span_id`. HTTP и gRPC
middleware подключают recover, трассировку, логирование и метрики. Входящие
HTTP и gRPC-вызовы, запросы к PostgreSQL, исходящий gRPC-вызов, Kafka publish и
consume создают spans

Обязательные метрики:

- `http.server.request.duration`
- `http.server.active_requests`
- `db.client.operation.duration`
- `tripgo.trips.created`
- `tripgo.trips.completed`
- `tripgo.trips.active`
- `tripgo.positions.saved`
- `tripgo.stale_checks{result}`
- `tripgo.position_requests.queue.size`
- `tripgo.position_requests.workers.active`
- `tripgo.position_requests{result}`
- `tripgo.position_requests.duration{result}`
- `rpc.server.duration`
- `rpc.client.duration`
- `messaging.publish.duration`
- `tripgo.events.published{event_type,result}`
- `tripgo.commands.consumed{result}`
- `tripgo.consumer.lag` — лаг consumer-группы в топике команд, запрашивается у брокера каждые 5 секунд
- `tripgo.retry.attempts{operation,outcome}` — повторы, успехи и исчерпание попыток или бюджета
- `tripgo.ratelimit.decisions{operation,result}` — разрешённые и отклонённые попытки Push
- `tripgo.cache.requests{result}` — попадания и промахи
- `tripgo.cache.size` — число записей в кеше
- `tripgo.cache.evictions{reason}` — вытеснения по времени жизни или размеру

В `http.route` записывается шаблон маршрута без UUID. Недоступность OTLP
collector не мешает обработке HTTP-запросов. Адреса Jaeger и Grafana выводит
`tripgoctl connect`

## Опрос устаревших поездок

```text
scanner -> bounded queue -> workers -> gRPC Push Service
```

Scanner раз в `POSITION_CHECK_INTERVAL` одним SQL-запросом выбирает активные
поездки, у которых координат не было дольше `POSITION_STALE_AFTER`. Ограниченная
очередь защищает память, а фиксированный пул ограничивает число одновременных
запросов к Push Service. Одна поездка не ставится в очередь повторно. После
сохранения координаты ожидающая задача отменяется и учитывается как
`tripgo.position_requests{result="cancelled"}`

Постановка в очередь неблокирующая. Если очередь заполнена, новая задача
дропается, записывается `Warn` и увеличивается
`tripgo.stale_checks{result="dropped"}`.
Поездка снова попадёт в выборку на следующем тике, если координата так и не
пришла

## Устойчивость

Для вызова Push и публикации в Kafka (события и DLQ) сервис по умолчанию делает
до трёх попыток. Базовая пауза начинается со 100 мс и удваивается. Сервис
добавляет разброс ±20% и ограничивает задержку двумя секундами. Общий таймаут
включает паузы. У всех попыток один дедлайн. Если первая попытка заняла всё
отведённое время, повторов не будет.

- Запрос к Push повторяется при `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `RESOURCE_EXHAUSTED`.
  При `RESOURCE_EXHAUSTED` приоритет имеет задержка из `Retry-After` в метаданных gRPC.
  При `INVALID_ARGUMENT` повторов нет.
- Публикация в Kafka повторяется при временных ошибках брокера, таймаутах и обрывах связи.
  Если отмена одной записи прервала отправку всей пачки, сервис повторяет
  только публикации с ещё активным контекстом.
  Ошибки авторизации и превышение размера сообщения завершают публикацию.

Все воркеры используют общий token bucket. Каждая попытка Push расходует один
токен. Запас до `PUSH_RATE_LIMIT_BURST` пополняется со скоростью `PUSH_RATE_LIMIT_RPS`.
Без токена воркер сразу отклоняет задачу, чтобы не задерживать очередь.
Поездку без свежих координат сканер снова найдёт на следующем тике.

## Кеш поездок (вариант B)

HTTP GET поездки и gRPC `GetTrip` используют общий кеш. Хеш UUID определяет шард
со своим мьютексом и списком LRU. Ёмкость распределена между шардами.
Срок жизни проверяется при чтении и фоновой очистке раз в `CACHE_TTL`.

При одновременных промахах по одному ID в PostgreSQL уходит один запрос.
После коммита создания поездки (включая Kafka), завершения или сохранения
координаты кеш сбрасывается по ID. Начатое до сброса чтение не может вернуть
старую версию в кеш.

## Kafka

Форматы сообщений описаны в `contracts/events/README.md`

| Топик | Назначение | Ключ | Заголовки |
|---|---|---|---|
| `trip.events.v1` | событие `TripCompletedEvent` | `trip_id` | `event_type`, `event_id`, `content-type` |
| `trip.commands.v1` | команда `CreateTripCommand` | `driver_id` | `content-type` |
| `trip.commands.v1.dlq` | необработанные команды | исходный ключ | исходные и `dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at` |

Consumer работает в группе `trip-service`. Партиции обрабатываются независимо,
а сообщения внутри одной партиции — последовательно. Оффсет коммитится вручную
только после успешной обработки или успешной отправки в DLQ

- новая команда создаёт поездку и запись в `processed_commands` в одной транзакции (`ok`)
- повторный `command_id` пропускается (`duplicate`)
- при ошибке разбора или обработки команда уходит в DLQ (`dlq`)

Событие может потеряться при ошибке публикации или падении процесса между
коммитом поездки и публикацией. Если публикация вернула ошибку, сервис отвечает
успешно и записывает ошибку в лог и `tripgo.events.published{result="error"}`

## Переменные окружения

Примеры значений в `.env.example`. `PUSH_HTTP_URL` и `PUSH_ADMIN_URL`
необязательны, остальные настройки нужны для запуска сервиса

| Переменная | Пример | Назначение |
|---|---|---|
| `HTTP_ADDR` | `:8080` | адрес HTTP-сервера |
| `LOG_LEVEL` | `info` | уровень логирования |
| `SHUTDOWN_TIMEOUT` | `10s` | общий бюджет graceful shutdown |
| `DATABASE_URL` | `postgres://...` | строка подключения к PostgreSQL |
| `DATABASE_MAX_CONNS` | `10` | максимальный размер пула |
| `DATABASE_MIN_CONNS` | `2` | минимальный размер пула |
| `DATABASE_MAX_CONN_LIFETIME` | `30m` | максимальное время жизни соединения |
| `DATABASE_CONNECT_TIMEOUT` | `5s` | таймаут подключения и стартового `Ping` |
| `DATABASE_QUERY_TIMEOUT` | `3s` | таймаут запросов к БД |
| `HTTP_READ_TIMEOUT` | `10s` | таймаут чтения запроса |
| `HTTP_READ_HEADER_TIMEOUT` | `5s` | таймаут чтения заголовков |
| `HTTP_WRITE_TIMEOUT` | `15s` | таймаут записи ответа |
| `HTTP_IDLE_TIMEOUT` | `60s` | таймаут keep-alive соединения |
| `OTEL_SERVICE_NAME` | `trip-service` | имя сервиса в телеметрии |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `http://localhost:4318` | адрес OTLP collector |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `http/protobuf` | протокол OTLP exporter |
| `OTEL_RESOURCE_ATTRIBUTES` | `service.namespace=tripgo,deployment.environment=local` | атрибуты ресурса OpenTelemetry |
| `OTEL_TRACES_SAMPLER` | `parentbased_always_on` | стратегия сэмплирования трейсов |
| `POSITION_CHECK_INTERVAL` | `30s` | период поиска устаревших поездок |
| `POSITION_STALE_AFTER` | `60s` | допустимый возраст последней координаты |
| `POSITION_WORKERS` | `4` | число worker-горутин |
| `POSITION_QUEUE_SIZE` | `100` | ёмкость очереди задач |
| `PUSH_HTTP_URL` | `http://localhost:8090` | HTTP-адрес заглушки |
| `PUSH_ADMIN_URL` | `http://localhost:8091` | admin API заглушки для ручной проверки |
| `PUSH_REQUEST_TIMEOUT` | `1s` | общий бюджет задачи запроса координаты |
| `GRPC_ADDR` | `:9091` | адрес gRPC-сервера |
| `PUSH_GRPC_ADDR` | `localhost:9095` | gRPC-адрес Push Service |
| `BROKER_BROKERS` | `localhost:19092` | адреса брокеров через запятую |
| `BROKER_REQUEST_TIMEOUT` | `3s` | бюджет публикации с повторами или таймаут обращения к Kafka |
| `TRIP_EVENTS_TOPIC` | `trip.events.v1` | топик событий поездок |
| `TRIP_COMMANDS_TOPIC` | `trip.commands.v1` | топик команд поездок |
| `TRIP_COMMANDS_DLQ_TOPIC` | `trip.commands.v1.dlq` | DLQ команд |
| `CONSUMER_GROUP` | `trip-service` | consumer group |
| `PUSH_RETRY_MAX_ATTEMPTS` | `3` | максимум попыток Push или Kafka, включая первую |
| `PUSH_BACKOFF_INITIAL` | `100ms` | базовая пауза перед первым повтором |
| `PUSH_BACKOFF_MAX` | `2s` | верхняя граница вычисленной паузы |
| `PUSH_BACKOFF_MULTIPLIER` | `2.0` | множитель пауз, больше 1 |
| `PUSH_BACKOFF_JITTER` | `0.2` | относительный разброс в диапазоне (0, 1] |
| `PUSH_RATE_LIMIT_RPS` | `20` | скорость пополнения запаса токенов Push |
| `PUSH_RATE_LIMIT_BURST` | `40` | ёмкость лимитера Push |
| `CACHE_TTL` | `30s` | срок жизни записи |
| `CACHE_MAX_ENTRIES` | `10000` | общая ёмкость кеша |
| `CACHE_SHARDS` | `16` | число шардов, не больше `CACHE_MAX_ENTRIES` |

## Проверка

```bash
make generate
make build
make test
make lint
make migrate-status
```

Проверка HTTP:

```bash
curl -i http://localhost:8080/health
curl -i http://localhost:8080/ready

curl -i -X POST http://localhost:8080/api/v1/trips \
  -H 'Content-Type: application/json' \
  -d '{
    "user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c",
    "driver_id":"8860b315-ec86-42eb-a17c-7c163d721ff5",
    "start_point":{"latitude":59.9398,"longitude":30.3146},
    "end_point":{"latitude":59.929,"longitude":30.3626},
    "price":1450
  }'

curl -i http://localhost:8080/api/v1/trips/<TRIP_ID>
curl -i -X POST http://localhost:8080/api/v1/trips/<TRIP_ID>/positions \
  -H 'Content-Type: application/json' \
  -d "{\"coordinates\":{\"latitude\":59.93,\"longitude\":30.33},\"recorded_at\":\"$(date -u +%FT%TZ)\"}"
curl -i http://localhost:8080/api/v1/trips/<TRIP_ID>/positions
curl -i -X POST http://localhost:8080/api/v1/trips/<TRIP_ID>/finish
```

Проверка gRPC:

```bash
grpcurl -plaintext localhost:9091 list
grpcurl -plaintext -d '{"trip_id":"<TRIP_ID>"}' \
  localhost:9091 tripgo.trip.v1.TripService/GetTrip
```

В Redpanda Console проверьте `trip.events.v1` после завершения поездки. Отправьте
в `trip.commands.v1` валидную команду, её повтор с тем же `command_id` и битое
сообщение. Ссылку на Console и команды `rpk` выводит `tripgoctl connect`

Полный откат миграций удаляет локальные данные:

```bash
make migrate-down
make migrate-down
make migrate-down
make migrate-down
make migrate-down
make migrate
```

При остановленной БД `/health` продолжает возвращать `200`, а `/ready`
возвращает `503`:

```bash
tripgoctl environment stop
curl -i http://localhost:8080/health
curl -i http://localhost:8080/ready
tripgoctl environment start
```

По `SIGINT` или `SIGTERM` один `SHUTDOWN_TIMEOUT` ограничивает остановку
HTTP- и gRPC-серверов, Kafka consumer, scanner и workers, закрытие producer,
клиента Push Service, пула PostgreSQL и телеметрии. Consumer дорабатывает текущее
сообщение перед остановкой. Недоступность брокера не останавливает HTTP и gRPC.
`service stopped` записывается после успешного завершения всех действий. При
исчерпании бюджета ошибка записывается в лог и процесс завершается с кодом `1`

## Решения

### Уровень изоляции

Транзакции используют `READ COMMITTED` — стандартный уровень PostgreSQL.
Необходимые конкурентные гарантии обеспечиваются ограничением БД и условным
`UPDATE`, поэтому более строгий уровень изоляции не требуется

### Менеджер транзакций

`TxManager.Do` открывает транзакцию и помещает её в `context.Context`.
Репозиторий берёт из контекста транзакцию либо использует пул, если транзакции
нет. `nil` из callback приводит к `COMMIT`, ошибка или паника — к `ROLLBACK`.
Вложенный `Do` переиспользует текущую транзакцию. Бизнес-логика не зависит от
`pgx` и не принимает транзакцию аргументом

Создание поездки и начальной записи истории выполняется в одной транзакции

### Конкурентные ограничения

Частичный уникальный индекс `trips_driver_id_active_unique_idx` запрещает две
активные поездки одного водителя. Ошибка PostgreSQL `23505` по этому индексу
преобразуется в `driver_busy`

Завершение выполняется одним `UPDATE` с условием `status = 'active'`. Поэтому
при двух параллельных запросах только один возвращает `200`, второй —
`409 trip_completed`, а `finished_at` не перезаписывается

## Остановка окружения

```bash
tripgoctl environment stop
```
