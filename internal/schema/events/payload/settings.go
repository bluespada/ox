package payload

type SettingChangedPayload struct {
	FileCwd string
}

type SettingWritePayload[T any] struct {
	Value T
}

type SettingLoadPayload[T any] struct {
	Value T
}
