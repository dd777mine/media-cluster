// Пакет tray: значок возле часов. На Linux и без рабочего стола его нет, программа работает так же.
package tray

// Item — строка меню. Пустой текст — разделитель.
type Item struct {
	Text  string
	Do    func()
	Off   bool // показать, но не давать нажать
	Check bool
	Bold  bool
}
