package tui

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"strings"
	"syscall"
)

// Language is a per-dashboard translation catalogue. English is the fallback.
type Language struct {
	messages map[string]string
}

var errLanguage = errors.New("--lang: expected auto, en or ru")

// ResolveLanguage gives an explicit selection precedence over the message locale.
func ResolveLanguage(choice string) (Language, error) {
	var english Language

	switch choice {
	case "auto":
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if locale := os.Getenv(key); locale != "" {
				choice = locale

				break
			}
		}
	case "en", "ru":
	default:
		return english, errLanguage
	}

	code := strings.ToLower(choice)
	if index := strings.IndexAny(code, "_-.@"); index >= 0 {
		code = code[:index]
	}

	if code == "ru" {
		return Language{messages: russian()}, nil
	}

	return english, nil
}

// Russian reports whether Russian messages were selected.
func (lang Language) Russian() bool {
	return lang.messages != nil
}

// Text translates a fixed interface string, never device or certificate data.
func (lang Language) Text(key string) string {
	if translation, ok := lang.messages[key]; ok {
		return translation
	}

	return key
}

// Error keeps the original diagnostic for unknown failures.
func (lang Language) Error(err error) string {
	if lang.messages == nil {
		return err.Error()
	}

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "Время ожидания истекло"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "Соединение отклонено. Проверьте адрес и запуск прокси"
	case errors.Is(err, fs.ErrPermission):
		return "Недостаточно прав: " + err.Error()
	case errors.Is(err, fs.ErrExist):
		return "Файл или каталог уже существует: " + err.Error()
	case errors.Is(err, fs.ErrNotExist):
		if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
			return "Не найдено: " + pathErr.Path
		}
	}

	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		if translated, ok := lang.messages[cause.Error()]; ok {
			return translated
		}
	}

	return err.Error()
}

func russian() map[string]string {
	messages := russianDashboard()
	maps.Copy(messages, russianCertificates())
	maps.Copy(messages, russianDoctor())

	return messages
}

func russianDoctor() map[string]string {
	//nolint:gosec // G101: these are translated key-permission labels, not secrets.
	return map[string]string{
		"Doctor": "Диагностика", "CHECK": "ПРОВЕРКА",
		"Check files and access in --cert-dir":  "Проверьте файлы и права в --cert-dir",
		"Check the issuer and refresh the CRL":  "Проверьте издателя и обновите CRL",
		"Check usbipd and its TCP port":         "Проверьте usbipd и его TCP-порт",
		"Check the client proxy and --tcp-port": "Проверьте клиентский прокси и --tcp-port",
		"Check UDP, server name and peer trust": "Проверьте UDP, имя сервера и доверенные CA",
		"FAIL":                                  "Ошибка", "WARN": "Внимание", "SKIP": "Пропущено",
		"Kernel release":                                       "Версия ядра",
		"USB export driver":                                    "Драйвер экспорта USB",
		"Imported USB devices":                                 "Подключённые USB-устройства",
		"USB/IP device list":                                   "Список устройств USB/IP",
		"Supply --quic-server HOST:PORT":                       "Укажите --quic-server HOST:PORT",
		"Fix credentials first":                                "Сначала проверьте файлы mTLS",
		"Matching private key":                                 "Соответствие ключа сертификату",
		"Private key permissions":                              "Права на закрытый ключ",
		"Restrict key permissions to 0600":                     "Ограничьте права на ключ до 0600",
		"CRL signature and dates":                              "Подпись и срок действия CRL",
		"No revocation list":                                   "Нет списка отзыва",
		"Certificate role and dates":                           "Назначение и срок сертификата",
		"Peer CA bundle":                                       "Доверенные CA другой стороны",
		"expected a CA certificate":                            "Ожидается сертификат CA",
		"Passed: %d · Warnings: %d · Errors: %d · Skipped: %d": "Успешно: %d · Внимание: %d · Ошибки: %d · Пропущено: %d",
	}
}

func russianCertificates() map[string]string {
	return map[string]string{
		"Manage certificates":                    "Управление сертификатами",
		"Expires soon":                           "Скоро истекает",
		"Service directory":                      "Каталог сервиса",
		"Destination":                            "Куда установить",
		createCA:                                 "Создать центр сертификации",
		issueCert:                                "Выпустить сертификат",
		installCert:                              "Установить сертификаты",
		rotateCert:                               "Заменить сертификаты",
		revokeCert:                               "Отозвать сертификат",
		refreshCRL:                               "Создать или обновить CRL",
		identityName:                             "Имя",
		dnsName:                                  "DNS-имя или IP",
		outputDir:                                "Новый каталог",
		caDir:                                    "Каталог CA",
		validDays:                                "Срок в днях",
		certPath:                                 "Сертификат PEM",
		keyPath:                                  "Путь к ключу",
		peerPath:                                 "CA другой стороны",
		"Keep the signing key on a secure host.": "Храните ключ CA на защищённой машине.",
		"Create a new key and certificate.":      "Будут созданы новый ключ и сертификат.",
		"Install without overwriting existing files.":   "Существующие файлы не перезаписываются.",
		"Replace the identity, key and peer CA.":        "Будут заменены сертификат, ключ и доверенные CA.",
		"Permanently add a certificate to the CA list.": "Сертификат будет отозван без возможности отмены.",
		"Sign ca.crl.pem and preserve revocations.":     "Подписать ca.crl.pem с сохранением списка отзывов.",
		"↑↓ select   Enter open   Esc back":             "↑↓ выбор   Enter открыть   Esc назад",
		"Tab next   Enter continue   Esc back":          "Tab поле   Enter далее   Esc назад",
		"Apply?  [y] Yes  [n] Edit":                     "Применить?  [д] Да  [н] Изменить",
		"Required field":                                "Заполните поле",
		"Enter a duration from 1 to 3650 days":          "Укажите срок от 1 до 3650 дней",
		"Installed. Restart usb-quic-%s.service":        "Готово. Перезапустите usb-quic-%s.service",
		"Distribute ca.crl.pem · %d revoked · until %s": "Передайте ca.crl.pem · отозвано: %d · до %s",
		"Created": "Создано",
		"server name must be a DNS hostname or IP address":           "Укажите DNS-имя или IP-адрес сервера",
		"expected a valid signing CA with enough remaining lifetime": "Проверьте CA и оставшийся срок действия",
		"certificate does not match the requested role":              "Сертификат не соответствует роли",
		"expected a leaf certificate issued by this CA":              "Нужен сертификат узла, выданный этим CA",
		"certificate expired or not yet valid":                       "Сертификат просрочен или ещё не действует",
	}
}

func russianDashboard() map[string]string {
	return map[string]string{
		serverRole: "сервер", "client": "клиент",
		"Local USB":                          "Локальные USB",
		"Choose a workspace":                 "Выберите режим",
		"↑↓ select   Enter open   q quit":    "↑↓ выбор   Enter открыть   q выход",
		"Resize to %d×%d or larger · q quit": "Увеличьте терминал до %d×%d · q выход",
		"DEVICE / IDENTITY":                  "УСТРОЙСТВО / СЕРТИФИКАТ",
		"STATE":                              "СОСТОЯНИЕ",
		"Devices":                            "Устройства", "Exported": "Экспорт", "Remote": "Удалённые",
		"Ports": "Порты", "Certificates": "Сертификаты",
		"No local USB devices found":       "Локальные USB-устройства не найдены",
		"No devices bound to usbip-host":   "Нет устройств, привязанных к usbip-host",
		"No devices exported by this host": "Сервер не экспортирует устройства",
		"No imported USB devices":          "Нет подключённых USB-устройств",
		"No service certificates":          "Нет сертификатов сервиса",
		"%d of %d":                         "%d из %d", "Filter": "Фильтр",
		"Loading…":                                               "Загрузка…",
		"Could not load data · r retry":                          "Ошибка загрузки · r повторить",
		"No matches · Esc clear filter":                          "Ничего не найдено · Esc сбросить фильтр",
		"%s %s?  [y] Yes  [n] No":                                "%s %s?  [д] Да  [н] Нет",
		"Applying change…":                                       "Выполняется…",
		"Type to filter   Enter done   Esc clear":                "Введите запрос   Enter готово   Esc сбросить",
		"Esc cancel   Export disconnects the local driver":       "Esc отмена   Экспорт отключит локальный драйвер",
		"Esc cancel   This changes USB device access":            "Esc отмена   Изменится доступ к USB-устройству",
		"↑↓ move  Tab next  / find  r reload  Esc roles  q quit": "↑↓ выбор Tab далее / поиск r обнов. Esc роли q выход",
		"Local": "Локально", "Export": "Экспортировать", "Stop export": "Остановить экспорт",
		"Attach": "Подключить", "Detach": "Отключить", "Port %02d": "Порт %02d",
		"Exported %s":                            "Экспорт включён: %s",
		"Stopped exporting %s":                   "Экспорт остановлен: %s",
		"Attached %s to port %02d":               "Устройство %s подключено к порту %02d",
		"Detached port %02d":                     "Порт %02d отключён",
		"list local USB":                         "Список локальных устройств",
		"list remote USB":                        "Список удалённых устройств",
		"vhci_hcd controller not found":          "Контроллер vhci_hcd не найден",
		"no free vhci_hcd port":                  "Нет свободных портов vhci_hcd",
		"usb device not found":                   "USB-устройство не найдено",
		"usb hubs cannot be bound to usbip-host": "USB-концентраторы нельзя экспортировать",
		"usb device is not bound to usbip-host":  "Устройство не привязано к usbip-host",
		"list ports":                             "Список портов", "check": "Проверка",
		"Cannot read": "Ошибка чтения", "Unavailable": "Недоступно",
		"Expired": "Срок истёк", "Not yet valid": "Ещё не действует", "In date": "Действует",
		"Expires %s  ·  Issuer %s  ·  Serial %X": "До %s  ·  Издатель %s  ·  Номер %X",
		"USB device %04x:%04x":                   "USB-устройство %04x:%04x",
		"Device Available":                       "Доступно", "Device in Use": "Занято", "Device Error": "Ошибка устройства",
		"Port Available": "Порт свободен", "Port Initializing": "Инициализация",
		"Port in Use": "Порт занят", "Port Error": "Ошибка порта", "Unknown Status": "Неизвестно",
		"Unknown Speed": "Скорость неизвестна", "Wireless": "Беспроводное",
		"Low Speed(1.5Mbps)": "1,5 Мбит/с", "Full Speed(12Mbps)": "12 Мбит/с",
		"High Speed(480Mbps)": "480 Мбит/с", "Super Speed(5000Mbps)": "5 Гбит/с",
		"(Defined at Interface level)": "Класс задан интерфейсом",
		"Communications":               "Связь", "Human Interface Device": "Устройство ввода",
		"CDC Data": "Данные CDC", "Miscellaneous Device": "Прочее",
		"Vendor Specific Class": "Класс производителя", "unknown class": "класс неизвестен",
		"unknown subclass": "подкласс неизвестен", "Boot Interface Subclass": "Загрузочный интерфейс",
		"Abstract (modem)": "Модем", "unknown protocol": "протокол неизвестен",
		"Interface Association": "Объединение интерфейсов", "Mouse": "Мышь",
	}
}
