# MAIN

Клиент Android подключается к `https://main.ctrlfr.ee`. Для сборки нужны JDK 17 или 21, Android SDK 35 и Gradle 8.12. Из каталога `android` запусти `gradle assembleDebug`.

## Сервер на CtrlFree

Точка входа Go — `go run main.go`. Для шаблона Python 3 на Linux x86‑64 используй `python3 run.py` и положи рядом `x.xz`. Сервер принимает `CTRLFREE_DOMAIN=main.ctrlfr.ee`, `CTRLFREE_URL=https://main.ctrlfr.ee` и `CTRLFREE_PORT=8000`. При обновлении используй прежний постоянный `DATA_DIR` с базой и ключом. После запуска `GET /healthz` должен вернуть `{"status":"ok","version":"0.3.0"}`.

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

## Android

В Android 0.3.1 кнопка «Создать 2FA» начинает настройку и открывает Google Authenticator. Если приложение отсутствует, открывается его страница в Google Play. Если запись не открылась автоматически, скопируй ключ, в Google Authenticator нажми «+», выбери «Ввести ключ настройки», затем подтверди настройку свежим кодом в MAIN.

Новая сборка устанавливается отдельно от 0.2.0. Существующий аккаунт и его TOTP можно использовать для входа. Прежняя локальная история и ключи чатов в эту версию не переносятся. Для переписки через новый протокол обоим участникам нужна новая версия.
