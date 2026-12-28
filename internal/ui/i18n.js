'use strict';
/* Переводы интерфейса (en, uk). Исходные строки в остальных файлах остаются русскими:
   здесь они подменяются прямо в DOM. Переводим только точные совпадения со словарём
   и явные шаблоны, чтобы не трогать имена файлов, пути и имена устройств. */
{
const LANGS={ru:'Русский',en:'English',uk:'Українська'};
let lang=localStorage.getItem('lang');
if(!LANGS[lang]){const n=(navigator.language||'').toLowerCase();lang=n.startsWith('uk')?'uk':n.startsWith('ru')?'ru':'en';localStorage.setItem('lang',lang)}
document.documentElement.lang=lang;

/* переключатель языка: в шапке, а на странице приглашения над заголовком */
const sel=document.createElement('select');
sel.id='lang';sel.setAttribute('aria-label','Language');sel.title='Language';
for(const[k,v]of Object.entries(LANGS))sel.add(new Option(v,k,false,k==lang));
sel.addEventListener('change',e=>{e.stopPropagation();localStorage.setItem('lang',sel.value);location.reload()});
const gear=document.querySelector('header [data-go=set]'),big=document.querySelector('#main .big');
if(gear)gear.before(sel);else if(big&&document.querySelector('#web'))big.prepend(sel);

if(lang!='ru'){
const en=lang=='en',L2=(a,b)=>en?a:b;

/* числа и даты: вместо ru-RU берём формат выбранного языка */
const LOC=en?'en-GB':'uk-UA';
const wrap=(P,m)=>{const f=P[m];P[m]=function(l,o){return f.call(this,l=='ru-RU'?LOC:l,o)}};
wrap(Number.prototype,'toLocaleString');
for(const m of['toLocaleString','toLocaleTimeString','toLocaleDateString'])wrap(Date.prototype,m);

/* словарь: русский|английский|украинский */
const RAW=String.raw`
Разделы|Sections|Розділи
Очередь|Queue|Черга
Папки|Folders|Папки
Устройства|Devices|Пристрої
Внимание|Attention|Увага
Настройки|Settings|Налаштування
Отпусти, чтобы добавить|Drop to add|Відпусти, щоб додати
Закрыть|Close|Закрити
Отмена|Cancel|Скасувати
Сохранить|Save|Зберегти
Создать|Create|Створити
Сохранено|Saved|Збережено
Копировать|Copy|Копіювати
Скопировано|Copied|Скопійовано
Не скопировалось|Could not copy|Не скопіювалося
Программа не отвечает|The program is not responding|Програма не відповідає
Не получилось|Something went wrong|Не вдалося
Не нашёл адрес этого ПК в домашней сети|Could not find this PC's address on the home network|Не знайшов адресу цього ПК у домашній мережі
Нет связи|Offline|Немає зв’язку
нет связи|offline|немає зв’язку
, нет связи|, offline|, немає зв’язку
Связь есть|Connected|Зв’язок є
Нет связи с сервером.|No connection to the server.|Немає зв’язку з сервером.
Нет связи с сервером. Пробую ещё…|No connection to the server. Retrying…|Немає зв’язку з сервером. Пробую ще…
Этот ПК не считает: рабочая часть программы не запущена.|This PC is not encoding: the worker part of the program is not running.|Цей ПК не рахує: робочу частину програми не запущено.
Запустить|Start it|Запустити
Этот браузер не подключён|This browser is not connected|Цей браузер не підключений
Попроси у владельца ссылку: «Устройства», «Доступ», «Пригласить». Открой её здесь.|Ask the owner for a link: “Devices”, “Access”, “Invite”. Open it here.|Попроси у власника посилання: «Пристрої», «Доступ», «Запросити». Відкрий його тут.
другой ПК|another PC|інший ПК
Ждёт старта|Waiting to start|Чекає на старт
В очереди|Queued|У черзі
Передаётся|Transferring|Передається
Кодируется|Encoding|Кодується
Пауза|Pause|Пауза
Проверяется|Verifying|Перевіряється
Возвращается|Returning|Повертається
Готово|Done|Готово
Готово (проверь метаданные)|Done (check metadata)|Готово (перевір метадані)
Оригинал|Original|Оригінал
Остановлено|Stopped|Зупинено
Ошибка|Error|Помилка
Битый исходник|Broken source file|Пошкоджений вихідний файл
Все|All|Усі
В работе|Active|У роботі
Ждут|Waiting|Чекають
Файл|File|Файл
Папка|Folder|Папка
ПК · карта|PC · GPU|ПК · карта
Статус|Status|Статус
Прогресс|Progress|Прогрес
Ср. FPS|Avg FPS|Сер. FPS
Макс. FPS|Max FPS|Макс. FPS
Скорость|Speed|Швидкість
До|Before|До
После|After|Після
Битрейт|Bitrate|Бітрейт
% от исх.|% of source|% від вих.
Время|Time|Час
Кадр, кодек|Frame, codec|Кадр, кодек
Длина|Duration|Тривалість
Сбросить фильтр|Reset filter|Скинути фільтр
Ничего не найдено.|Nothing found.|Нічого не знайдено.
Действия|Actions|Дії
Очередь пуста|The queue is empty|Черга порожня
Перетащи сюда видео или папку|Drag a video or folder here|Перетягни сюди відео або папку
Добавь видео или папку|Add a video or folder|Додай відео або папку
Файлы…|Files…|Файли…
Папка…|Folder…|Папка…
Сканер папок|Folder scanner|Сканер папок
Оригиналы не меняются и не двигаются. Сжатая копия появится рядом, в папке compressed.|Originals are never changed or moved. The compressed copy appears next to them, in the compressed folder.|Оригінали не змінюються і не переміщуються. Стиснена копія з’явиться поруч, у папці compressed.
Видео добавляют с ПК, на котором оно лежит. Здесь появится ход работы.|Videos are added from the PC where they are stored. Progress will appear here.|Відео додають з ПК, на якому воно лежить. Тут з’явиться хід роботи.
Кто считает|Who is encoding|Хто рахує
Пока ни одной видеокарты. Первая проверка занимает несколько секунд.|No graphics cards yet. The first check takes a few seconds.|Поки жодної відеокарти. Перша перевірка триває кілька секунд.
Файлы|Files|Файли
Запустить файлы, которые ждут старта. F9|Start the files waiting to start. F9|Запустити файли, що чекають на старт. F9
Старт|Start|Старт
Продолжить|Resume|Продовжити
Процессы замирают, файл не портится. Память карты остаётся занятой|Processes freeze, the file is not damaged. GPU memory stays occupied|Процеси завмирають, файл не псується. Пам’ять карти лишається зайнятою
Очередь остановлена. Продолжить|Queue stopped. Resume|Чергу зупинено. Продовжити
Стоп|Stop|Стоп
Добавить|Add|Додати
Найти файл или папку|Find a file or folder|Знайти файл або папку
Поиск|Search|Пошук
Сейчас / в среднем|Current / average|Зараз / у середньому
Записано|Written|Записано
Пауза этой карты|Pause this GPU|Пауза цієї карти
Остановить карту. Файл вернётся в очередь|Stop this GPU. The file returns to the queue|Зупинити карту. Файл повернеться в чергу
Сейчас ничего не кодируется.|Nothing is being encoded right now.|Зараз нічого не кодується.
Выбрано|Selected|Вибрано
Снять|Clear selection|Зняти
Только выбранные|Selected only|Лише вибрані
Следующими|Do next|Наступними
Настройки…|Settings…|Налаштування…
Перекодировать|Re-encode|Перекодувати
Убрать|Remove|Прибрати
Фильтр|Filter|Фільтр
Группы|Groups|Групи
по папкам|by folder|за папками
без групп|no groups|без груп
Колонки|Columns|Колонки
Панель файла (пробел)|File panel (Space)|Панель файлу (пробіл)
Панель файла|File panel|Панель файлу
Только готовые файлы|Finished files only|Лише готові файли
По измеренной скорости работающих карт|Based on the measured speed of working GPUs|За виміряною швидкістю карт, що працюють
Осталось ≈|Remaining ≈|Залишилось ≈
меньше минуты|less than a minute|менше хвилини
Причина неизвестна|Unknown reason|Причина невідома
Оригинал не изменился.|The original was not changed.|Оригінал не змінився.
Повторить|Retry|Повторити
Убрать из списка|Remove from list|Прибрати зі списку
Всё верно|Looks right|Усе правильно
Открыть результат|Open result|Відкрити результат
Открыть оригинал|Open original|Відкрити оригінал
Ещё|More|Ще
Результат|Result|Результат
Размер|Size|Розмір
Поток|Bitrate|Потік
Кодек|Codec|Кодек
Кадр|Frame|Кадр
Поворот|Rotation|Поворот
Частота|Frame rate|Частота
Звук|Audio|Звук
Снято|Recorded|Знято
нет|none|немає
Проверка пройдена|Verification passed|Перевірку пройдено
Длина совпадает|Duration matches|Тривалість збігається
Последние секунды читаются|The last seconds are readable|Останні секунди читаються
Все дорожки звука на месте|All audio tracks are present|Усі звукові доріжки на місці
Размер и хеш сверены|Size and hash verified|Розмір і хеш звірені
Настройки файла|File settings|Налаштування файлу
Подробности|Details|Подробиці
субтитры|subtitles|субтитри
проверочная работа|test job|перевірочна робота
без звука|no audio|без звуку
копировать|copy|копіювати
Нет подходящих файлов|No matching files|Немає відповідних файлів
Из сканера…|From scanner…|Зі сканера…
Стоп после файла|Stop after the current file|Стоп після файлу
ничего не теряется|nothing is lost|нічого не втрачається
Стоп сейчас|Stop now|Стоп зараз
Продолжаем|Resuming|Продовжуємо
Пауза на всех картах. Память карт остаётся занятой|All GPUs paused. GPU memory stays occupied|Пауза на всіх картах. Пам’ять карт лишається зайнятою
Очередь продолжает работу|The queue continues|Черга продовжує роботу
Очередь работает|The queue is running|Черга працює
Перекодируем заново. Старый результат останется, пока новый не пройдёт проверку|Re-encoding. The old result stays until the new one passes verification|Перекодовуємо заново. Старий результат лишиться, доки новий не пройде перевірку
Запускаю|Starting|Запускаю
Открыть результат|Open result|Відкрити результат
Показать результат в Проводнике|Show result in Explorer|Показати результат у Провіднику
Показать оригинал в Проводнике|Show original in Explorer|Показати оригінал у Провіднику
Открыть папку результата|Open result folder|Відкрити папку результату
Открыть папку оригинала|Open original folder|Відкрити папку оригіналу
Закодировать только выбранные|Encode only the selected|Закодувати лише вибрані
Следующими в очереди|Next in queue|Наступними в черзі
В конец очереди|To the end of the queue|У кінець черги
Остановить файл|Stop file|Зупинити файл
Перекодировать заново|Re-encode|Перекодувати заново
Изменить настройки…|Change settings…|Змінити налаштування…
Сравнение и метаданные|Comparison and metadata|Порівняння та метадані
Пробел|Space|Пробіл
Копировать путь результата|Copy result path|Копіювати шлях результату
Копировать путь оригинала|Copy original path|Копіювати шлях оригіналу
Выбрать несколько|Select several|Вибрати кілька
Убрать все завершённые|Remove all finished|Прибрати всі завершені
Мой: 28,5|My: 28.5|Мій: 28,5
Архив: качество|Archive: quality|Архів: якість
Архив: баланс|Archive: balanced|Архів: баланс
Экономия места|Save space|Економія місця
Совместимость H.264|H.264 compatibility|Сумісність H.264
Максимум качества|Maximum quality|Максимум якості
30 FPS Турбо|30 FPS Turbo|30 FPS Турбо
Без звука|No audio|Без звуку
Профиль|Profile|Профіль
Сразу выставляет все настройки|Sets all options at once|Одразу виставляє всі налаштування
Свои настройки|Custom settings|Власні налаштування
Меньше = лучше и больше файл. 28,5 = эталон, 31 = экономия, 33 = агрессивно|Lower = better quality and a bigger file. 28.5 = reference, 31 = saving, 33 = aggressive|Менше = краще і більший файл. 28,5 = еталон, 31 = економія, 33 = агресивно
CQ (качество)|CQ (quality)|CQ (якість)
p1 быстрее, p7 лучше сжимает|p1 is faster, p7 compresses better|p1 швидше, p7 краще стискає
Пресет|Preset|Пресет
H.265 экономичнее, H.264 открывается везде|H.265 is more efficient, H.264 opens everywhere|H.265 економніший, H.264 відкривається всюди
Меньшая сторона кадра|Shorter side of the frame|Менша сторона кадру
Макс. высота|Max height|Макс. висота
Без ограничения|No limit|Без обмеження
Копировать = без потерь|Copy = lossless|Копіювати = без втрат
30 кадров, быстрее всего|30 fps, fastest|30 кадрів, найшвидше
Сохранить как свой профиль…|Save as my profile…|Зберегти як свій профіль…
Видео 60 fps станет 30 fps, лишние кадры не вернуть.|60 fps video becomes 30 fps; the dropped frames cannot be restored.|Відео 60 fps стане 30 fps, зайві кадри не повернути.
Добавить видео|Add video|Додати відео
Откуда|Source|Звідки
Путь к файлу или папке|Path to a file or folder|Шлях до файлу або папки
Путь|Path|Шлях
Добавить путь|Add path|Додати шлях
Результат появится рядом с оригиналом. Оригинал не меняется.|The result appears next to the original. The original is not changed.|Результат з’явиться поруч з оригіналом. Оригінал не змінюється.
Добавить и начать|Add and start|Додати й почати
Выбери файлы или папку, можно просто перетащить.|Choose files or a folder, or just drag them in.|Вибери файли або папку, можна просто перетягнути.
Укажи путь.|Enter a path.|Вкажи шлях.
Смотрю, что внутри…|Looking inside…|Дивлюся, що всередині…
Подходящих видео нет|No suitable videos|Відповідних відео немає
Добавляю…|Adding…|Додаю…
Настройки для новых файлов|Settings for new files|Налаштування для нових файлів
Эти файлы уже в работе или готовы. Готовые можно перекодировать заново|These files are already being processed or done. Finished ones can be re-encoded|Ці файли вже в роботі або готові. Готові можна перекодувати заново
Имя профиля|Profile name|Назва профілю
Сохранить профиль|Save profile|Зберегти профіль
Такое имя не подходит|This name cannot be used|Така назва не підходить
Профиль сохранён|Profile saved|Профіль збережено
Сжать|Compress|Стиснути
Субтитры|Subtitles|Субтитри
Сжать и субтитры|Compress and subtitles|Стиснути й субтитри
Куда складывать результат|Where to put results|Куди складати результат
Папка рядом с видео|Folder next to the video|Папка поруч з відео
Приписка к имени|Name suffix|Додаток до назви
Субтитры (речь в текст)|Subtitles (speech to text)|Субтитри (мовлення в текст)
Адрес распознавания|Recognition server address|Адреса розпізнавання
Ключ, если нужен|Key, if required|Ключ, якщо потрібен
Язык речи|Speech language|Мова мовлення
Определять самому|Detect automatically|Визначати самостійно
Распознаёт программа Tachyscribe. Этот ПК берётся за субтитры, только если адрес указан. Файл .srt появится рядом с видео.|Recognition is done by Tachyscribe. This PC takes subtitle jobs only if the address is set. The .srt file appears next to the video.|Розпізнає програма Tachyscribe. Цей ПК береться за субтитри, лише якщо адресу вказано. Файл .srt з’явиться поруч з відео.
Сохранить папки и субтитры|Save folders and subtitles|Зберегти папки та субтитри
Следить за папками|Watch folders|Стежити за папками
Новые видео из этих папок встают в очередь сами.|New videos from these folders are queued automatically.|Нові відео з цих папок стають у чергу самі.
Перестать следить|Stop watching|Припинити стежити
Путь к папке|Folder path|Шлях до папки
Путь к папке или пусто, чтобы выбрать|Folder path, or empty to choose|Шлях до папки або порожньо, щоб вибрати
Что делать|What to do|Що робити
Следить|Watch|Стежити
Что сделать|Action|Що зробити
Проба 20 секунд|20-second test|Проба 20 секунд
Покажет размер и качество до запуска|Shows size and quality before you start|Покаже розмір і якість до запуску
Сначала выбери видео|Choose a video first|Спочатку вибери відео
Сжимаю кусок из середины…|Compressing a clip from the middle…|Стискаю шматок із середини…
Смотреть «до»|Watch “before”|Дивитися «до»
Смотреть «после»|Watch “after”|Дивитися «після»
Больше не слежу|No longer watching|Більше не стежу
Исключено|Excluded|Виключено
Сжато|Compressed|Стиснуто
Сжато частично|Partly compressed|Стиснуто частково
Найдено|Found|Знайдено
Например, E:\Media|For example, E:\Media|Наприклад, E:\Media
Сканировать|Scan|Сканувати
Показывать сжатые|Show compressed|Показувати стиснуті
В очередь…|Add to queue…|У чергу…
Вернуть|Restore|Повернути
Исключить|Exclude|Виключити
Укажи папку и нажми «Сканировать». Ничего не меняется и не запускается.|Enter a folder and press “Scan”. Nothing is changed or started.|Вкажи папку та натисни «Сканувати». Нічого не змінюється і не запускається.
Выбрать все|Select all|Вибрати все
Выбрать|Select|Вибрати
Видео|Videos|Відео
Состояние|State|Стан
Видео не нашлось.|No videos found.|Відео не знайшлося.
Папки возвращены|Folders restored|Папки повернено
Папки исключены вместе с вложенными. Вернуть можно здесь же|Folders excluded with their subfolders. You can restore them here|Папки виключено разом із вкладеними. Повернути можна тут же
Раздел|Section|Розділ
ПК и карты|PCs and GPUs|ПК та карти
Доступ|Access|Доступ
доступ отключён|access disabled|доступ вимкнено
остановлена|stopped|зупинена
ПК занят хозяином, до отмены|PC in use by its owner until cancelled|ПК зайнятий власником до скасування
пауза, память карты занята|paused, GPU memory occupied|пауза, пам’ять карти зайнята
очередь остановлена|queue stopped|чергу зупинено
считает чужой файл|encoding another user's file|рахує чужий файл
готова, подходящих файлов нет|ready, no suitable files|готова, відповідних файлів немає
Речь в текст|Speech to text|Мовлення в текст
Текст и субтитры|Text and subtitles|Текст і субтитри
Сначала скачай распознавание|Download speech recognition first|Спочатку завантаж розпізнавання
Речь распознаёт сервер по адресу из настроек.|Speech is recognized by the server set in settings.|Мовлення розпізнає сервер за адресою з налаштувань.
Распознавание на этом ПК готово.|Speech recognition on this PC is ready.|Розпізнавання на цьому ПК готове.
Распознавание готово|Speech recognition is ready|Розпізнавання готове
На этом ПК нет видеокарты NVIDIA: субтитры посчитает другой ПК кластера.|This PC has no NVIDIA GPU: another PC in the cluster will make the subtitles.|На цьому ПК немає відеокарти NVIDIA: субтитри зробить інший ПК кластера.
Скачать распознавание (около 50 МБ)|Download speech recognition (about 50 MB)|Завантажити розпізнавання (близько 50 МБ)
Другой сервер (необязательно)|Another server (optional)|Інший сервер (необов’язково)
пусто: считать на этом ПК|empty: use this PC|порожньо: рахувати на цьому ПК
Распознаёт программа Tachyscribe, нужна видеокарта NVIDIA и около 1,8 ГБ видеопамяти. Файл .srt появится рядом с видео.|Tachyscribe does the recognition; it needs an NVIDIA GPU and about 1.8 GB of video memory. The .srt file appears next to the video.|Розпізнає програма Tachyscribe, потрібна відеокарта NVIDIA і близько 1,8 ГБ відеопам’яті. Файл .srt з’явиться поруч із відео.
скачивает обновление|downloading an update|завантажує оновлення
обновится после текущего файла|will update after the current file|оновиться після поточного файлу
запускает новую версию|starting the new version|запускає нову версію
Попробовать снова|Try again|Спробувати знову
Подключить ПК|Connect a PC|Підключити ПК
Этот ПК занят|This PC is busy|Цей ПК зайнятий
Занять этот ПК|Reserve this PC|Зайняти цей ПК
Карта|GPU|Карта
Сейчас|Now|Зараз
Кодировщик|Encoder|Кодувальник
Температура|Temperature|Температура
Память занята|Memory used|Пам’ять зайнята
этот ПК|this PC|цей ПК
на связи|online|на зв’язку
занят хозяином|in use by owner|зайнятий власником
Вернуть или продлить|Release or extend|Повернути або продовжити
Занять ПК|Reserve PC|Зайняти ПК
Готово:|Done:|Готово:
Кодировщик:|Encoder:|Кодувальник:
Память:|Memory:|Пам’ять:
Подходящей видеокарты нет: этот ПК только отдаёт и принимает свои файлы.|No suitable graphics card: this PC only sends and receives its own files.|Відповідної відеокарти немає: цей ПК лише віддає та приймає свої файли.
Ещё не выходил на связь после запуска сервера.|Has not connected since the server started.|Ще не виходив на зв’язок після запуску сервера.
Пока ни одного ПК.|No PCs yet.|Поки жодного ПК.
Вернуть в работу|Return to work|Повернути в роботу
ПК снова считает|The PC is encoding again|ПК знову рахує
Файлы сразу уйдут другим, память карт освободится|Files move to other PCs right away and GPU memory is freed|Файли одразу підуть іншим, пам’ять карт звільниться
Занять на 2 часа|Reserve for 2 hours|Зайняти на 2 години
ПК занят на 2 часа|PC reserved for 2 hours|ПК зайнято на 2 години
Занять до утра|Reserve until morning|Зайняти до ранку
ПК занят до утра|PC reserved until morning|ПК зайнято до ранку
Занять, пока не верну|Reserve until I release it|Зайняти, доки не поверну
ПК занят до отмены|PC reserved until cancelled|ПК зайнято до скасування
Считать только на этом ПК|Encode only on this PC|Рахувати лише на цьому ПК
Считать на всех ПК|Encode on all PCs|Рахувати на всіх ПК
Считают все ПК|All PCs are encoding|Рахують усі ПК
Пробуем снова|Trying again|Пробуємо знову
Карта остановлена, файл вернулся в очередь|GPU stopped, the file returned to the queue|Карту зупинено, файл повернувся в чергу
Карта на паузе|GPU paused|Карта на паузі
Карта работает|GPU is working|Карта працює
Все ПК|All PCs|Усі ПК
Не отправляет, только считает|Sends nothing, only encodes|Не надсилає, лише рахує
нет ПК, которые считают|no encoding PCs|немає ПК, які рахують
только свои|own only|лише свої
Пригласить|Invite|Запросити
Группы ПК…|PC groups…|Групи ПК…
Права проверяет сервер, а не программа на чужом ПК|Permissions are checked by the server, not by the program on the other PC|Права перевіряє сервер, а не програма на чужому ПК
Участник|Member|Учасник
Куда отправляет задачи|Sends jobs to|Куди надсилає завдання
Чьи задачи считает|Encodes jobs of|Чиї завдання рахує
Видит|Sees|Бачить
Управляет|Controls|Керує
владелец|owner|власник
отключён|disabled|вимкнений
ждёт подключения|waiting to connect|чекає підключення
Отправляет:|Sends to:|Надсилає:
Считает для:|Encodes for:|Рахує для:
Видит:|Sees:|Бачить:
Управляет:|Controls:|Керує:
всю очередь|the whole queue|всю чергу
свои файлы|own files|свої файли
всеми ПК|all PCs|усіма ПК
своими ПК|own PCs|своїми ПК
Изменить…|Edit…|Змінити…
Чтобы посчитать чужой файл, ПК получает его копию и удаляет её после работы. Личное видео отправляй только на ПК, которым доверяешь.|To encode someone else's file, a PC receives a copy and deletes it afterwards. Send private videos only to PCs you trust.|Щоб порахувати чужий файл, ПК отримує його копію та видаляє її після роботи. Особисте відео надсилай лише на ПК, яким довіряєш.
Куда может отправлять задачи|Where they can send jobs|Куди може надсилати завдання
На все ПК|To all PCs|На всі ПК
, и на новые тоже|, including new ones|, і на нові теж
ПК|PCs|ПК
Остальное|Other|Інше
Видит всю очередь, а не только свои файлы|Sees the whole queue, not only own files|Бачить усю чергу, а не лише свої файли
Управляет чужими ПК и задачами|Controls other users' PCs and jobs|Керує чужими ПК та завданнями
Отправляет только на отмеченные ПК.|Sends only to the checked PCs.|Надсилає лише на позначені ПК.
Ничего не отмечено: считает чужие задачи, сам никуда не отправляет.|Nothing checked: encodes others' jobs but sends nowhere.|Нічого не позначено: рахує чужі завдання, сам нікуди не надсилає.
Имя|Name|Ім’я
Имя устройства|Device name|Назва пристрою
браузер|browser|браузер
Включить|Enable|Увімкнути
Отключить|Disable|Вимкнути
Пока нет|None yet|Поки немає
Владелец может всё.|The owner can do everything.|Власник може все.
Отозвать ссылки|Revoke links|Відкликати посилання
Включить участника|Enable member|Увімкнути учасника
Отключить участника|Disable member|Вимкнути учасника
Открыть сервер для других|Open the server to others|Відкрити сервер для інших
Сейчас сервер работает только для этого ПК. Чтобы подключать другие ПК и телефон, его надо открыть для домашней сети.|The server currently works only for this PC. To connect other PCs and a phone, open it to the home network.|Зараз сервер працює лише для цього ПК. Щоб підключати інші ПК і телефон, його треба відкрити для домашньої мережі.
Windows может спросить разрешение для сети: разреши «Частные сети». Войти всё равно можно только по приглашению. Когда этот ПК выключен, остальные доделают текущий файл и подождут.|Windows may ask for network permission: allow “Private networks”. Joining still requires an invitation. When this PC is off, the others finish the current file and wait.|Windows може запитати дозвіл для мережі: дозволь «Приватні мережі». Увійти все одно можна лише за запрошенням. Коли цей ПК вимкнений, інші дороблять поточний файл і зачекають.
Открыть и продолжить|Open and continue|Відкрити й продовжити
Позвать устройство к себе|Invite a device|Запросити пристрій до себе
Эта ссылка подключает чужое устройство к тебе. Чтобы самому подключиться к чужому кластеру: шестерёнка, «Кластер».|This link connects another device to you. To join someone else's cluster yourself: gear icon, “Cluster”.|Це посилання підключає чужий пристрій до тебе. Щоб самому підключитися до чужого кластера: шестерня, «Кластер».
Кому|For|Кому
Мне: ещё один мой ПК или телефон|Me: another PC or phone of mine|Мені: ще один мій ПК або телефон
Новый участник|New member|Новий учасник
Например, Друг|For example, Friend|Наприклад, Друг
Ссылка действует|Link is valid for|Посилання діє
1 час|1 hour|1 годину
1 день|1 day|1 день
7 дней|7 days|7 днів
навсегда|forever|назавжди
Сколько устройств|How many devices|Скільки пристроїв
на 1 устройство|for 1 device|на 1 пристрій
на 5 устройств|for 5 devices|на 5 пристроїв
на 100 устройств|for 100 devices|на 100 пристроїв
Ссылка «навсегда» работает, пока не отзовёшь: «Доступ», «Изменить…», «Отозвать ссылки».|A “forever” link works until you revoke it: “Access”, “Edit…”, “Revoke links”.|Посилання «назавжди» працює, доки не відкличеш: «Доступ», «Змінити…», «Відкликати посилання».
Создать ссылку|Create link|Створити посилання
Ссылка готова|The link is ready|Посилання готове
Ссылка|Link|Посилання
Открой её на новом устройстве. На ПК скачается программа, в которой уже есть адрес сервера и права, вводить ничего не надо. На телефоне откроется панель.|Open it on the new device. A PC downloads the program with the server address and permissions already inside, nothing to type. A phone opens the panel.|Відкрий його на новому пристрої. На ПК завантажиться програма, в якій уже є адреса сервера та права, вводити нічого не треба. На телефоні відкриється панель.
Без экрана|Headless|Без екрана
Группы ПК|PC groups|Групи ПК
Группой удобно давать права: добавил ПК в группу, и всем, у кого она отмечена, он стал доступен.|Groups make permissions easy: add a PC to a group and everyone who has that group checked can use it.|Групою зручно давати права: додав ПК у групу, і всім, у кого вона позначена, він став доступний.
Новая группа|New group|Нова група
Имя группы|Group name|Назва групи
Сохранено, действует сразу|Saved, takes effect immediately|Збережено, діє одразу
Все ссылки этого участника больше не действуют|All links of this member no longer work|Усі посилання цього учасника більше не діють
Участник снова в кластере|The member is back in the cluster|Учасник знову в кластері
Участник отключён, его ПК больше не получат файлов|Member disabled, their PCs will receive no more files|Учасника вимкнено, його ПК більше не отримають файлів
Устройство включено|Device enabled|Пристрій увімкнено
Устройство отключено|Device disabled|Пристрій вимкнено
Группа сохранена|Group saved|Групу збережено
Проверь дату съёмки|Check the recording date|Перевір дату зйомки
и ещё|and more|та ще
Видео целое, но дата в результате отличается от оригинала.|The video is intact, but the date in the result differs from the original.|Відео ціле, але дата в результаті відрізняється від оригіналу.
Сжимать нечего, повторов не будет. Оригинал не тронут.|Nothing to compress, no retries. The original is untouched.|Стискати нічого, повторів не буде. Оригінал не зачеплено.
Программа уже пробовала несколько раз. Оригинал не тронут.|The program has already tried several times. The original is untouched.|Програма вже пробувала кілька разів. Оригінал не зачеплено.
Показать|Show|Показати
Всё в порядке. Здесь появится только то, что нужно решить тебе.|All good. Only things that need your decision will appear here.|Усе гаразд. Тут з’явиться лише те, що треба вирішити тобі.
Отмечено как верное|Marked as correct|Позначено як правильне
Повторим|Will retry|Повторимо
Повторим следующими|Will retry next|Повторимо наступними
Пойдут следующими|They will go next|Підуть наступними
Перенесено в конец|Moved to the end|Перенесено в кінець
Убрано из списка, файлы на месте|Removed from the list, files stay in place|Прибрано зі списку, файли на місці
Убрано из списка, сами файлы на месте|Removed from the list, the files themselves stay in place|Прибрано зі списку, самі файли на місці
Остановлено, начнутся заново|Stopped, will start over|Зупинено, почнуться заново
Вид|Appearance|Вигляд
Тема|Theme|Тема
Как в системе|System|Як у системі
Светлая|Light|Світла
Тёмная|Dark|Темна
Этот ПК|This PC|Цей ПК
Имя в кластере|Name in cluster|Ім’я в кластері
Рабочая часть|Worker|Робоча частина
работает, закрытие окна её не останавливает. Закрыть совсем: значок возле часов, «Выход»|running; closing the window does not stop it. To quit completely: the icon near the clock, “Exit”|працює, закриття вікна її не зупиняє. Закрити зовсім: значок біля годинника, «Вихід»
не запущена|not running|не запущена
Запуск|Startup|Запуск
вместе с системой|with the system|разом із системою
Версия|Version|Версія
Папки, доступные программе|Folders available to the program|Папки, доступні програмі
Сервер не может попросить у этого ПК ничего за их пределами. Папка попадает сюда, когда ты из неё что-то добавляешь.|The server cannot request anything from this PC outside them. A folder gets here when you add something from it.|Сервер не може попросити в цього ПК нічого за їх межами. Папка потрапляє сюди, коли ти з неї щось додаєш.
Исключения сканера|Scanner exclusions|Винятки сканера
Папки по имени|Folders by name|Папки за назвою
Программа установится для этого пользователя и будет запускаться вместе с системой. Отключить можно в настройках.|The program installs for this user and starts with the system. You can turn that off in Settings.|Програма встановиться для цього користувача і запускатиметься разом із системою. Вимкнути можна в налаштуваннях.
Программа скачана с сервера|The program was downloaded from server|Програму завантажено з сервера
, адрес и права уже внутри.|, the address and permissions are already inside.|, адреса та права вже всередині.
Подключить|Connect|Підключити
Или другой главный ПК|Or another main PC|Або інший головний ПК
Подключить этот ПК|Connect this PC|Підключити цей ПК
Уже есть главный ПК?|Already have a main PC?|Уже є головний ПК?
Открой на нём программу. Он появится в этом списке.|Open the program on it. It will appear in this list.|Відкрий на ньому програму. Він з’явиться в цьому списку.
Ищу в сети…|Searching the network…|Шукаю в мережі…
Искать снова|Search again|Шукати знову
Не нашёлся: ввести адрес или ссылку|Not found: enter an address or link|Не знайшовся: ввести адресу або посилання
192.168.1.5 или ссылка-приглашение|192.168.1.5 or an invitation link|192.168.1.5 або посилання-запрошення
Адрес главного ПК или ссылка|Main PC address or link|Адреса головного ПК або посилання
Адрес написан на главном ПК: «Настройки», раздел «Кластер».|The address is shown on the main PC: “Settings”, section “Cluster”.|Адреса написана на головному ПК: «Налаштування», розділ «Кластер».
Создать свой кластер|Create your own cluster|Створити свій кластер
Этот ПК станет главным, а ты его администратором: он хранит очередь, остальные подключаются к нему. Windows может спросить разрешение для сети: разреши «Частные сети».|This PC becomes the main one and you its administrator: it keeps the queue and the others connect to it. Windows may ask for network permission: allow “Private networks”.|Цей ПК стане головним, а ти його адміністратором: він зберігає чергу, інші підключаються до нього. Windows може запитати дозвіл для мережі: дозволь «Приватні мережі».
Сделать этот ПК главным|Make this PC the main one|Зробити цей ПК головним
Подключиться|Connect|Підключитися
Главный ПК не найден. Проверь, что он включён, в той же сети и на нём открыта программа.|Main PC not found. Check that it is on, on the same network and the program is open.|Головний ПК не знайдено. Перевір, що він увімкнений, у тій самій мережі й на ньому відкрита програма.
Подключено. Открываю…|Connected. Opening…|Підключено. Відкриваю…
Подключаюсь…|Connecting…|Підключаюся…
На главном ПК запрос отклонили|The request was declined on the main PC|На головному ПК запит відхилили
Подтверди на главном ПК|Confirm on the main PC|Підтверди на головному ПК
Ответа нет 10 минут. Попробуй ещё раз|No answer for 10 minutes. Try again|Відповіді немає 10 хвилин. Спробуй ще раз
Этот ПК главный|This PC is the main one|Цей ПК головний
Этот ПК подключён к главному|This PC is connected to the main one|Цей ПК підключений до головного
Адрес для других|Address for others|Адреса для інших
На другом ПК открой программу: этот ПК найдётся сам.|Open the program on the other PC: this PC will be found automatically.|На іншому ПК відкрий програму: цей ПК знайдеться сам.
Другие ПК|Other PCs|Інші ПК
Разрешить подключаться|Allow connections|Дозволити підключатися
Главный ПК|Main PC|Головний ПК
Кластер|Cluster|Кластер
Роль|Role|Роль
Другой кластер|Another cluster|Інший кластер
Отключиться и выбрать другой…|Disconnect and choose another…|Відключитися та вибрати інший…
Чтобы вставить чужую ссылку или найти другой главный ПК, сначала отключись.|To paste someone else's link or find another main PC, disconnect first.|Щоб вставити чуже посилання або знайти інший головний ПК, спочатку відключися.
Чтобы вставить чужую ссылку или найти другой главный ПК, сначала отключись. Позвать устройство к себе: «Устройства», «Подключить ПК».|To paste someone else's link or find another main PC, disconnect first. To invite a device: “Devices”, “Connect a PC”.|Щоб вставити чуже посилання або знайти інший головний ПК, спочатку відключися. Запросити пристрій: «Пристрої», «Підключити ПК».
Разрешить|Allow|Дозволити
Отклонить|Decline|Відхилити
Разрешено, ПК сейчас подключится|Allowed, the PC will connect now|Дозволено, ПК зараз підключиться
Отклонено|Declined|Відхилено
Отключиться от кластера?|Disconnect from the cluster?|Відключитися від кластера?
Этот ПК главный.|This PC is the main one.|Цей ПК головний.
Очередь остановится у всех подключённых ПК, пока этот снова не станет главным.|The queue stops on all connected PCs until this one becomes the main PC again.|Черга зупиниться на всіх підключених ПК, доки цей знову не стане головним.
Видео и очередь на диске останутся.|Videos and the queue stay on disk.|Відео та черга на диску залишаться.
Этот ПК перестанет считать и отправлять файлы. Незаконченное вернётся в очередь.|This PC will stop encoding and sending files. Unfinished work returns to the queue.|Цей ПК перестане рахувати та надсилати файли. Незакінчене повернеться в чергу.
Видео на диске останутся. Подключиться снова можно в любой момент.|Videos stay on disk. You can reconnect at any time.|Відео на диску залишаться. Підключитися знову можна будь-коли.
Отключиться|Disconnect|Відключитися
Отключаюсь…|Disconnecting…|Відключаюся…
Приглашение в Media Cluster|Invitation to Media Cluster|Запрошення в Media Cluster
Подключить этот ПК, чтобы он сжимал видео|Connect this PC so it compresses video|Підключити цей ПК, щоб він стискав відео
Скачай и открой программу. Адрес сервера и права уже внутри, вводить ничего не надо.|Download and open the program. The server address and permissions are already inside, nothing to type.|Завантаж і відкрий програму. Адреса сервера та права вже всередині, вводити нічого не треба.
Скачать для Windows|Download for Windows|Завантажити для Windows
Windows может предупредить о неизвестной программе: нажми «Подробнее», потом «Выполнить в любом случае».|Windows may warn about an unknown program: click “More info”, then “Run anyway”.|Windows може попередити про невідому програму: натисни «Докладніше», потім «Усе одно виконати».
Linux, в том числе без экрана|Linux, including headless|Linux, зокрема без екрана
Только смотреть и управлять|View and control only|Лише дивитися та керувати
Для телефона или браузера. Видео на этом устройстве не сжимается.|For a phone or browser. Video is not compressed on this device.|Для телефона або браузера. Відео на цьому пристрої не стискається.
Открыть панель|Open panel|Відкрити панель
Сервер не отвечает|The server is not responding|Сервер не відповідає
Телефон|Phone|Телефон
Браузер|Browser|Браузер
В браузере путь к файлу не виден. Укажи его через «Добавить»|A browser cannot see file paths. Enter the path via “Add”|У браузері шлях до файлу не видно. Вкажи його через «Додати»
`;
const DICT=new Map;
for(const line of RAW.split('\n')){const p=line.split('|');if(p.length==3)DICT.set(p[0],en?p[1]:p[2])}

/* кусочки для шаблонов */
const N='\\d[\\d\\u00a0\\u202f ,.]*';
const F=N+' (?:файл|файла|файлов)',PP=N+' (?:папка|папки|папок)';
const U={'ТБ':'TB','ГБ':'GB','МБ':'MB','КБ':'KB','Мбит/с':'Mbit/s','Мбит':'Mbit'};
const units=s=>en?s.replace(/Мбит\/с|Мбит|ТБ|ГБ|МБ|КБ/g,u=>U[u]):s;
/* множественное число: «3 файла», «2 папки» */
const many=s=>s.replace(/(\d[\d\u00a0\u202f ,.]*) (файлов|файла|файл|папок|папки|папка)/g,(m,n,w)=>{
 const folder=w[0]=='п';
 if(!en)return folder?m:n+' '+({'файл':'файл','файла':'файли','файлов':'файлів'})[w];
 return n+' '+(folder?'folder':'file')+(n.trim()=='1'?'':'s')});
const age=s=>s=='меньше минуты'?DICT.get(s):en?s.replace(/ мин$/,' min').replace(/ ч$/,' h').replace(/ дн\.$/,' d'):s.replace(/ мин$/,' хв').replace(/ ч$/,' год').replace(/ дн\.$/,' дн.');
const AGE='меньше минуты|\\d+ (?:мин|ч|дн\\.)';
const or=s=>tr(s)??s;

/* шаблоны динамических строк. Группы с пользовательскими данными переносятся как есть */
const RULES=[];
const R=(re,fn)=>RULES.push([new RegExp('^'+re+'$','s'),fn]);
R('Скачиваю распознавание: (\\d+)%',n=>L2('Downloading speech recognition: ','Завантажую розпізнавання: ')+n+'%');
R('('+F+'|'+PP+')',a=>many(a));
R(': ('+F+')',a=>': '+many(a));
R('('+F+') заново',a=>many(a)+L2(' again',' заново'));
R('('+AGE+')',age);
R('[\\d\\s\\u00a0\\u202f.,→−%—]*(?:ТБ|ГБ|МБ|КБ|Мбит/с|Мбит)(?:[\\s→]+[\\d\\s\\u00a0\\u202f.,—]*(?:ТБ|ГБ|МБ|КБ)?)?',(...a)=>units(a[a.length-1]));
R('('+N+') из ('+N+')( ГБ)?',(a,b,g)=>a+L2(' of ',' з ')+b+units(g||''));
R('из ('+N+')',n=>L2('of ','з ')+n);
R(', меньше на (.+)',s=>L2(', saved ',', менше на ')+units(s));
R('\\(ср\\. ('+N+')\\)',n=>L2('(avg ','(сер. ')+n+')');
R('('+N+') млн кадров',n=>n+L2('M frames',' млн кадрів'));
R('('+N+') кадров',n=>n+L2(' frames',' кадрів'));
R('до (\\d+)',n=>L2('up to ','до ')+n);
R('(.+) · звук: (.+)',(a,x)=>or(a)+L2(' · audio: ',' · звук: ')+or(x));
R('звук: (.+)',s=>L2('audio: ','звук: ')+or(s));
R('(.*)\\. Сжато сильнее, с CQ (.+)',(a,n)=>or(a)+L2('. Compressed harder, with CQ ','. Стиснуто сильніше, з CQ ')+n);
R('Без перекодирования: (.*)',s=>L2('Not re-encoded: ','Без перекодування: ')+s);
R('Выбрано ('+N+')',n=>L2('Selected ','Вибрано ')+n);
R('Выбрано ('+PP+'), не сжато: ('+F+')',(a,b)=>L2('Selected: ','Вибрано: ')+many(a)+L2(', not compressed: ',', не стиснуто: ')+many(b));
R('('+PP+'), ('+F+'), (.+), сжато ('+N+')',(a,b,c,d)=>`${many(a)}, ${many(b)}, ${units(c)}, ${L2('compressed','стиснуто')} ${d}`);
R('Ищу видео… найдено (.+)',n=>L2('Searching for videos… found ','Шукаю відео… знайдено ')+n);
R('Показаны первые 3 000 из ('+N+')\\. Уточни папку\\.',n=>L2(`Showing the first 3,000 of ${n}. Narrow down the folder.`,`Показано перші 3 000 з ${n}. Уточни папку.`));
R('Стоп после файла: ('+N+')\\. Отменить',n=>L2(`Stop after file: ${n}. Undo`,`Стоп після файлу: ${n}. Скасувати`));
R('(Запущено|Настройки изменены|Настройки|Отмечено как верное|Повторим следующими|Повторим|Пойдут следующими|Перенесено в конец|Убрано из списка, сами файлы на месте|Убрано из списка, файлы на месте|Остановлено, начнутся заново|Остановлено): ('+F+')',(a,b)=>or(a)+': '+many(b));
R('(Убрано завершённых|Скопировано путей|Применить и к тем, что ждут старта): ('+N+')',(a,n)=>({'Убрано завершённых':L2('Finished removed','Прибрано завершених'),'Скопировано путей':L2('Paths copied','Скопійовано шляхів'),'Применить и к тем, что ждут старта':L2('Also apply to those waiting to start','Застосувати й до тих, що чекають на старт')})[a]+': '+n);
R('Кодируются только выбранные: ('+N+')\\. Остальные ждут старта',n=>L2(`Encoding only the selected: ${n}. The rest wait to start`,`Кодуються лише вибрані: ${n}. Решта чекають на старт`));
R('Добавлено: ('+F+')(?:, пропущено: ('+N+'))?',(a,b)=>L2('Added: ','Додано: ')+many(a)+(b?L2(', skipped: ',', пропущено: ')+b:''));
R('Нашлось: ('+F+'), (.+)',(a,b)=>L2('Found: ','Знайдено: ')+many(a)+', '+units(b));
R('Не попадут — (.*)',s=>L2('Will be skipped — ','Не потраплять — ')+s);
R('На диске свободно (.+)\\. Если видео почти не сожмутся, места не хватит\\.',s=>L2(`${units(s)} free on disk. If the videos barely shrink, there will not be enough space.`,`На диску вільно ${s}. Якщо відео майже не стиснуться, місця не вистачить.`));
R('Размер (.+)\\. Кодек и длину программа узнает, когда возьмёт файл\\.',s=>L2(`Size ${units(s)}. Codec and duration will be known once the file is picked up.`,`Розмір ${s}. Кодек і тривалість програма дізнається, коли візьме файл.`));
R('Пример: (.*)/отпуск(.*)\\.mp4\\. Оригинал не меняется никогда\\.',(d,s)=>L2(`Example: ${d}/vacation${s}.mp4. The original is never changed.`,`Приклад: ${d}/відпустка${s}.mp4. Оригінал не змінюється ніколи.`));
R(': кусок был (.+?), стал (.+?)\\. Весь файл (.+?) выйдет примерно (.+?)\\.',(a,b,c,d)=>en?`: the clip was ${units(a)}, now ${units(b)}. The whole file (${units(c)}) will be about ${units(d)}.`:`: шматок був ${a}, став ${b}. Увесь файл ${c} вийде приблизно ${d}.`);
R('(.*)\\. Сравни строку «Снято» ниже\\.',s=>s+L2('. Compare the “Recorded” row below.','. Порівняй рядок «Знято» нижче.'));
R('нет связи(?: ('+AGE+'))?(\\. Похоже, ПК спит)?',(a,b)=>L2('offline','немає зв’язку')+(a?' '+age(a):'')+(b?L2('. The PC is probably asleep','. Схоже, ПК спить'):''));
R('ПК занят хозяином до (.+)',s=>L2('PC in use by its owner until ','ПК зайнятий власником до ')+s);
R('версия ([^\\s,]+)(?:, (.+))?',(v,s)=>L2('version ','версія ')+v+(s?', '+or(s):''));
R('свободно (.+)',s=>en?units(s)+' free':'вільно '+s);
R('Обновление остановлено: (.+)\\. Остальные ПК не тронуты\\.',s=>L2('Update stopped: ','Оновлення зупинено: ')+or(s)+L2('. Other PCs are not affected.','. Інші ПК не зачеплені.'));
R('на ПК «(.*)» версия (\\S+) не заработала, вернулась прежняя',(p,v)=>L2(`on PC “${p}” version ${v} did not work, the previous one was restored`,`на ПК «${p}» версія ${v} не запрацювала, повернулася попередня`));
R('Есть версия (\\S+)\\. Сервер запущен вручную и сам не обновится: запусти его новой версией\\.',v=>L2(`Version ${v} is available. The server was started manually and will not update itself: start it with the new version.`,`Є версія ${v}. Сервер запущено вручну, і сам він не оновиться: запусти його новою версією.`));
R('Есть версия (\\S+)\\. Сначала обновляется сервер\\.',v=>L2(`Version ${v} is available. The server updates first.`,`Є версія ${v}. Спочатку оновлюється сервер.`));
R('Обновление до (\\S+): готово ('+N+') из ('+N+')\\. Остальные обновятся сами, когда закончат файл\\.',(v,a,b)=>L2(`Updating to ${v}: ${a} of ${b} done. The rest will update themselves after finishing their file.`,`Оновлення до ${v}: готово ${a} з ${b}. Інші оновляться самі, коли закінчать файл.`));
R('Этот ПК доделает текущий файл и сдаст его сам\\. Данные на (.+)\\.',t=>L2(`This PC will finish the current file and submit it on its own. Data as of ${t}.`,`Цей ПК доробить поточний файл і здасть його сам. Дані на ${t}.`));
R('ПК «(.*)»',p=>L2(`PC “${p}”`,`ПК «${p}»`));
R('\\((.*)\\) просит подключиться\\. Код',a=>`(${a}) `+L2('asks to connect. Code','просить підключитися. Код'));
R('На «(.*)» вверху окна появился запрос\\. Сверь код и нажми «Разрешить»\\.',p=>L2(`A request appeared at the top of the window on “${p}”. Compare the code and press “Allow”.`,`На «${p}» угорі вікна з’явився запит. Звір код і натисни «Дозволити».`));
R('Доступ: (.*)',n=>L2('Access: ','Доступ: ')+n);
R('Считает только «(.*)»',n=>L2(`Only “${n}” is encoding`,`Рахує лише «${n}»`));
R('Файл лежит на ПК «(.*)»',n=>L2(`The file is on PC “${n}”`,`Файл лежить на ПК «${n}»`));
R('Файл на ПК «(.*)»',n=>L2(`File is on PC “${n}”`,`Файл на ПК «${n}»`));
R('ждёт ПК «(.*)»',n=>L2(`waiting for PC “${n}”`,`чекає на ПК «${n}»`));
R('повтор: (.*)',s=>L2('retry: ','повтор: ')+s);
R('(?:Битый исходник): (.*)',s=>L2('Broken source file: ','Пошкоджений вихідний файл: ')+s);
R('(.*) и ещё ('+N+')',(a,n)=>a+L2(' and '+n+' more',' та ще '+n));
R('(Ждёт старта|В очереди|Передаётся|Кодируется|Пауза|Проверяется|Возвращается|Готово|Остановлено|Ошибка|Оригинал|Битый исходник|Готово \\(проверь метаданные\\)): (.*)',(a,b)=>or(a)+': '+or(b));
R('✓ (.+)',s=>tr(s)==null?null:'✓ '+tr(s));
R('(В очереди|Закодировать только выбранные|Убрать из списка) \\(('+N+')\\)',(a,n)=>or(a)+' ('+n+')');
/* несколько групп в колонке «Отправляет» */
R('группа «.*',(...a)=>a[a.length-1].replace(/группа «/g,L2('group «','група «')));

R('.* \\(отключено\\).*',(...a)=>a[a.length-1].replace(/ \(отключено\)/g,L2(' (disabled)',' (вимкнено)')));

function tr(s){
 let v=DICT.get(s);if(v!=null)return v;
 /* многострочный блок «Подробности»: переводим только начала строк */
 if(s.includes('\n')){const o=s.replace(/^(Добавлен|Начат|Готов|Считал): /gm,(m,k)=>({'Добавлен':L2('Added','Додано'),'Начат':L2('Started','Почато'),'Готов':L2('Finished','Готовий'),'Считал':L2('Encoded by','Рахував')})[k]+': ').replace(/^Не вышло на /gm,L2('Failed on ','Не вийшло на '));return o!=s?o:null}
 /* «ПК · карта: причина простоя» */
 const m=/^(.+ · .+?): (.+)$/.exec(s);if(m){const r=tr(m[2]);if(r!=null)return or(m[1])+': '+r}
 for(const[re,fn]of RULES){const g=re.exec(s);if(g){v=fn(...g.slice(1),s);if(v!=null)return v}}
 if(s.includes(' · ')){const a=s.split(' · '),b=a.map(or);if(b.some((x,i)=>x!==a[i]))return b.join(' · ')}
 return null}

/* узлы с пользовательскими данными не трогаем */
const DATA='.c-n,.c-g,.paths li,aside h2,td.name,.pcl>b,#found b,#lang,#lang option,script,style,textarea';
const done=new WeakMap;
function text(n){
 const s=n.nodeValue;if(!s||(!en&&done.get(n)===s)||!/[а-яёА-ЯЁ]/.test(s))return;
 if(n.parentElement?.matches(DATA))return;
 const t=s.trim(),v=tr(t);if(v==null||v===t)return;
 const out=s.replace(t,()=>v);done.set(n,out);n.nodeValue=out}
const ATTR=['placeholder','title','aria-label'];
function attr(e,a){
 const s=e.getAttribute(a);if(!s||!/[а-яёА-ЯЁ]/.test(s))return;
 const v=tr(s);if(v!=null&&v!==s)e.setAttribute(a,v)}
function walk(n){
 if(n.nodeType==3)return text(n);
 if(n.nodeType!=1)return;
 for(const a of ATTR)attr(n,a);
 for(let c=n.firstChild;c;c=c.nextSibling)walk(c)}

walk(document.body);
/* на странице приглашения имя устройства по умолчанию лежит в value */
const nm=document.querySelector('#web #name');if(nm&&DICT.has(nm.value))nm.value=DICT.get(nm.value);
new MutationObserver(l=>{for(const m of l){
 if(m.type=='characterData')text(m.target);
 else if(m.type=='attributes')attr(m.target,m.attributeName);
 else m.addedNodes.forEach(walk)}}).observe(document.body,{subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:ATTR});
}
}
