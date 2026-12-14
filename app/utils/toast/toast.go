package toast

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

type Toast struct {
	Type        string `json:"type,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

func Success(title string) Toast {
	return Toast{
		Type:  "success",
		Title: title,
	}
}

func Error(title string) Toast {
	return Toast{
		Type:  "error",
		Title: title,
	}
}

func Info(title string) Toast {
	return Toast{
		Type:  "info",
		Title: title,
	}
}

func Warning(title string) Toast {
	return Toast{
		Type:  "warning",
		Title: title,
	}
}

func (t Toast) SetDescription(description string) Toast {
	t.Description = description
	return t
}

func (t Toast) Flash(r *web.Request) {
	inertia.Flash(r, "toast", t)
}
