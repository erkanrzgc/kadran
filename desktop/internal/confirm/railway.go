package confirm

type ServiceAction int

const (
	DeployService ServiceAction = iota
	RestartService
)

func Railway(language Language, operation ServiceAction, name, project, environment, address string) Box {
	action, warning := "Deploy latest", "This builds the newest source and replaces the live deployment."
	if operation == RestartService {
		action, warning = "Restart", "The live service restarts and may be unavailable for a moment."
	}
	if language == Turkish {
		action, warning = "Son kodu yayınla", "Bu işlem kaynağın son halini derler ve canlıdaki yayının yerine geçirir."
		if operation == RestartService {
			action, warning = "Yeniden başlat", "Canlı servis yeniden başlar ve kısa süre erişilemeyebilir."
		}
	}
	if address == "" {
		address = "—"
	}
	return Box{Title: "Railway", Message: action + " · " + safe(name) + "? " + warning,
		Detail: safe(project) + " · " + safe(environment) + "\n" + safe(address),
		Cancel: text(language, "cancel", nil), Action: action}
}
