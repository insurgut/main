# MAIN 0.3.11

Клиент Android подключается к `https://main.ctrlfr.ee`. Для сборки нужны JDK 17 или 21, Android SDK 37 и Gradle 9.8.1. Из каталога `android` запусти `gradle assembleDebug`.

## Сервер на CtrlFree

Точка входа Go — `go run main.go`. Для шаблона Python 3 на Linux x86‑64 возьми `run.py`, `x.xz` и `requirements.txt` вместе из артефакта **MAIN-0.3.11-server**, затем запусти `python3 run.py`. Сервер принимает `CTRLFREE_DOMAIN=main.ctrlfr.ee`, `CTRLFREE_URL=https://main.ctrlfr.ee` и `CTRLFREE_PORT=8000`. При обновлении сохрани прежний постоянный `DATA_DIR` с базой и ключом. После запуска `GET /healthz` вернёт `{"status":"ok","version":"0.3.11"}`.

## API

| Метод и путь | Назначение |
| --- | --- |
| `POST /v1/auth/enroll` | Создать временную настройку TOTP по `username` |
| `POST /v1/auth/activate` | Подтвердить регистрацию через `ticket` и `code` |
| `POST /v1/auth/login/start` | Проверить `username` и `code`, выдать сессию или `requires_password` и `ticket` |
| `POST /v1/auth/login/password` | Завершить вход через `ticket` и `password` |
| `GET /v1/me`, `GET /v1/users/{identifier}` | Профиль с `avatar_url`, если загружена аватарка |
| `GET /v1/avatars/{identifier}` | Получить PNG по юзернейму для экрана входа |
| `PUT`, `DELETE /v1/me/avatar` | Сохранить или убрать аватарку |
| `PUT /v1/me/nickname` | Изменить отображаемый ник через `nickname` |
| `PUT /v1/auth/password` | Изменить облачный пароль через `code`, `current_password` и `new_password`. Пустой новый пароль снимает пароль |
| `PATCH /v1/messages/{seq}` | Изменить своё сообщение через `revision` и `ciphertext`. Для клиентов без PATCH есть `POST /v1/messages/{seq}/edit` |
| `DELETE /v1/messages/{seq}` | Удалить своё сообщение у участников чата |
| `GET /v1/messages/changes?after=0` | Получить изменения и удаления с курсором |
| `POST /v1/messages` | Отправить сообщение. Необязательный `reply_to` ссылается на сообщение в той же переписке |
| `GET /v1/chats/state?peer=alice` | Прочтение по чатам, реакции и личное закрепление для выбранной переписки |
| `PUT /v1/chats/{username}/read` | Пометить входящие прочитанными до `seq` |
| `PUT /v1/me/chat-reads` | Прочитать входящие в нескольких чатах до переданных `seqs` |
| `GET /v1/me/chat-folders` | Получить личные папки, их порядок и оформление вкладок |
| `PUT /v1/me/chat-folders` | Сохранить личные папки при совпадении `revision`. При конфликте сервер вернёт 409 |
| `PUT /v1/messages/{seq}/reaction` | Заменить свою реакцию. Пустая строка `emoji` удаляет реакцию |
| `PUT /v1/messages/{seq}/pin` | Закрепить или открепить сообщение у себя через `pinned` |

## Android

«Создать 2FA» в регистрации начинает настройку и передаёт запись в Aegis. Если Aegis отсутствует, кнопка открывает его страницу в Google Play. Для другого TOTP-приложения можно скопировать ключ вручную и подтвердить настройку свежим кодом.

Новая сборка устанавливается отдельно от 0.2.0. Существующий аккаунт и его TOTP можно использовать для входа. Прежняя локальная история и ключи чатов в эту версию не переносятся. Для переписки через новый протокол обоим участникам нужна новая версия.
