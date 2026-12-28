package notify

import (
	"fmt"
	"strings"
	"time"
)

// The kinds of the alerts.
const (
	ServerCPU          = "server_cpu"
	ServerMemory       = "server_memory"
	ServerDisk         = "server_disk"
	ServerOffline      = "server_offline"
	ContainerStopped   = "container_stopped"
	ContainerUnhealthy = "container_unhealthy"
	CheckFailed        = "check_failed"
	CertificateEnding  = "certificate_ending"
	BackupFailed       = "backup_failed"
	DeployFailed       = "deploy_failed"
	ImageOutdated      = "image_outdated"
)

// Kinds lists the kinds of the alerts, in the order in which people see them.
var Kinds = []string{ServerCPU, ServerMemory, ServerDisk, ServerOffline, ContainerStopped, ContainerUnhealthy, CheckFailed, CertificateEnding, BackupFailed, DeployFailed, ImageOutdated}

// Languages are the ones of the messages.
var Languages = []string{"en", "es"}

// The moments of an alert.
const (
	// Started is a new problem, Still one that nobody solved, and Ended one that
	// is gone.
	Started = "started"
	Still   = "still"
	Ended   = "ended"
)

// Notice is something about an alert to tell people.
type Notice struct {
	ID         int64             `json:"id"`
	Moment     string            `json:"moment"`
	Kind       string            `json:"kind"`
	Server     int64             `json:"server"`
	ServerName string            `json:"serverName"`
	Subject    string            `json:"subject"`
	Facts      map[string]string `json:"facts"`
	StartedAt  time.Time         `json:"startedAt"`
	EndedAt    time.Time         `json:"endedAt,omitzero"`
}

// words are the texts of the messages of one language. What is between braces is
// a fact of the alert, or its subject. Each kind has a title, a sentence, and the
// title of its end. A sentence can depend on the fact "reason".
type words map[string]string

var texts = map[string]words{
	"en": {
		"test.title": "This is a test",
		"test.body":  "The alerts of the panel will arrive here.",
		"many":       "{count} alerts",
		"still":      "still",
		"server":     "Server",
		"since":      "Since {at}",
		"lasted":     "From {from} to {to}",
		"panel":      "OpenDeploy, the panel of this server.",

		"server_cpu.title":          "Processor over {limit} %",
		"server_cpu.body":           "It used {percent} % in the last {minutes} minutes.",
		"server_cpu.ended":          "The processor is fine again",
		"server_memory.title":       "Memory over {limit} %",
		"server_memory.body":        "It used {percent} % in the last {minutes} minutes.",
		"server_memory.ended":       "The memory is fine again",
		"server_disk.title":         "Disk over {limit} %",
		"server_disk.body":          "It has {percent} % in use, and {free} free.",
		"server_disk.ended":         "The disk has space again",
		"server_offline.title":      "The server does not answer",
		"server_offline.body":       "The panel cannot enter it.",
		"server_offline.docker":     "Its Docker does not answer.",
		"server_offline.ended":      "The server answers again",
		"container_stopped.title":   "{subject} stopped",
		"container_stopped.body":    "It ended with the code {code}.",
		"container_stopped.memory":  "It ran out of memory.",
		"container_stopped.loop":    "It starts and stops again and again. The last code was {code}.",
		"container_stopped.ended":   "{subject} is fine again",
		"container_unhealthy.title": "{subject} does not work",
		"container_unhealthy.body":  "Its own health check fails.",
		"container_unhealthy.ended": "{subject} works again",

		"check_failed.title":             "{subject} does not answer",
		"check_failed.body":              "It could not be visited {tries} times in a row.",
		"check_failed.name":              "Nobody knows its name: look at its DNS.",
		"check_failed.timeout":           "It takes too long to answer.",
		"check_failed.certificate":       "Its certificate is not good.",
		"check_failed.connection":        "It does not accept the connection.",
		"check_failed.status":            "It answered with the status {status}.",
		"check_failed.text":              "It answered without the text that it has to have.",
		"check_failed.redirect":          "It redirects too many times.",
		"check_failed.forbidden_address": "Its address is one that the panel does not visit.",
		"check_failed.private_address":   "Its address is of a private network, and only an administrator can add one.",
		"check_failed.ended":             "{subject} answers again",
		"certificate_ending.title":       "The certificate of {subject} is about to end",
		"certificate_ending.body":        "It ends on {date}. Nobody renewed it yet.",
		"certificate_ending.ended":       "The certificate of {subject} is new",

		"backup_failed.title":  "The backup {subject} failed",
		"backup_failed.body":   "There is no new copy in {place}. The page of the backups says why.",
		"backup_failed.moved":  "The copies of this server wait: an administrator has to say that its data is there.",
		"backup_failed.ended":  "The backup {subject} works again",
		"deploy_failed.title":  "The deployment of {subject} failed",
		"deploy_failed.body":   "The version of before is still running. The page of the stack says why.",
		"deploy_failed.ended":  "{subject} is deployed again",
		"image_outdated.title": "There are newer images",
		"image_outdated.body":  "{count} to update: {images}.",
		"image_outdated.ended": "Every image is up to date",
	},
	"es": {
		"test.title": "Esto es una prueba",
		"test.body":  "Las alertas del panel llegarán aquí.",
		"many":       "{count} alertas",
		"still":      "sigue",
		"server":     "Servidor",
		"since":      "Desde {at}",
		"lasted":     "De {from} a {to}",
		"panel":      "OpenDeploy, el panel de este servidor.",

		"server_cpu.title":          "Procesador por encima del {limit} %",
		"server_cpu.body":           "Usó el {percent} % en los últimos {minutes} minutos.",
		"server_cpu.ended":          "El procesador vuelve a estar bien",
		"server_memory.title":       "Memoria por encima del {limit} %",
		"server_memory.body":        "Usó el {percent} % en los últimos {minutes} minutos.",
		"server_memory.ended":       "La memoria vuelve a estar bien",
		"server_disk.title":         "Disco por encima del {limit} %",
		"server_disk.body":          "Tiene el {percent} % en uso, y {free} libres.",
		"server_disk.ended":         "El disco vuelve a tener espacio",
		"server_offline.title":      "El servidor no responde",
		"server_offline.body":       "El panel no puede entrar en él.",
		"server_offline.docker":     "Su Docker no responde.",
		"server_offline.ended":      "El servidor vuelve a responder",
		"container_stopped.title":   "{subject} se detuvo",
		"container_stopped.body":    "Terminó con el código {code}.",
		"container_stopped.memory":  "Se quedó sin memoria.",
		"container_stopped.loop":    "Arranca y se detiene una y otra vez. El último código fue {code}.",
		"container_stopped.ended":   "{subject} vuelve a estar bien",
		"container_unhealthy.title": "{subject} no funciona",
		"container_unhealthy.body":  "Su propia comprobación de salud falla.",
		"container_unhealthy.ended": "{subject} vuelve a funcionar",

		"check_failed.title":             "{subject} no responde",
		"check_failed.body":              "No se pudo visitar {tries} veces seguidas.",
		"check_failed.name":              "Nadie conoce su nombre: revisa su DNS.",
		"check_failed.timeout":           "Tarda demasiado en responder.",
		"check_failed.certificate":       "Su certificado no es bueno.",
		"check_failed.connection":        "No acepta la conexión.",
		"check_failed.status":            "Respondió con el estado {status}.",
		"check_failed.text":              "Respondió sin el texto que debe tener.",
		"check_failed.redirect":          "Redirige demasiadas veces.",
		"check_failed.forbidden_address": "Su dirección es una que el panel no visita.",
		"check_failed.private_address":   "Su dirección es de una red privada, y solo un administrador puede añadir una.",
		"check_failed.ended":             "{subject} vuelve a responder",
		"certificate_ending.title":       "El certificado de {subject} está por terminar",
		"certificate_ending.body":        "Termina el {date}. Nadie lo ha renovado todavía.",
		"certificate_ending.ended":       "El certificado de {subject} es nuevo",

		"backup_failed.title":  "La copia {subject} falló",
		"backup_failed.body":   "No hay una copia nueva en {place}. La página de las copias dice por qué.",
		"backup_failed.moved":  "Las copias de este servidor están en espera: un administrador tiene que decir que sus datos están ahí.",
		"backup_failed.ended":  "La copia {subject} vuelve a funcionar",
		"deploy_failed.title":  "El despliegue de {subject} falló",
		"deploy_failed.body":   "La versión anterior sigue en marcha. La página del stack dice por qué.",
		"deploy_failed.ended":  "{subject} se desplegó de nuevo",
		"image_outdated.title": "Hay imágenes más nuevas",
		"image_outdated.body":  "{count} por actualizar: {images}.",
		"image_outdated.ended": "Todas las imágenes están al día",
	},
}

func fill(text string, facts map[string]string) string {
	pairs := make([]string, 0, 2*len(facts))
	for name, value := range facts {
		pairs = append(pairs, "{"+name+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Line is a notice in the words of a language.
type Line struct {
	Title string
	Body  string
}

// Say writes a notice in a language.
func Say(language string, n Notice) Line {
	in, found := texts[language]
	if !found {
		in = texts["en"]
	}
	facts := map[string]string{"subject": n.Subject}
	for name, value := range n.Facts {
		facts[name] = value
	}
	if n.Moment == Ended {
		return Line{Title: fill(in[n.Kind+".ended"], facts), Body: fill(in["lasted"], map[string]string{"from": moment(n.StartedAt), "to": moment(n.EndedAt)})}
	}
	title := fill(in[n.Kind+".title"], facts)
	if n.Moment == Still {
		title += " (" + in["still"] + ")"
	}
	body, found := in[n.Kind+"."+n.Facts["reason"]]
	if !found {
		body = in[n.Kind+".body"]
	}
	return Line{Title: title, Body: fill(body, facts) + "\n" + fill(in["since"], map[string]string{"at": moment(n.StartedAt)})}
}

func moment(at time.Time) string { return at.UTC().Format("2006-01-02 15:04 UTC") }

// message is what one way to notify sends at once.
type message struct {
	Notices []Notice `json:"notices"`
	// Test says that somebody only wants to know whether it arrives.
	Test bool `json:"test,omitempty"`
}

// marks tell the moments apart where there are no colors.
var marks = map[string]string{Started: "🔴", Still: "🔴", Ended: "🟢"}

// write says a message in a language: a line for its subject, and all of it.
func write(language string, m message) (subject, body string) {
	in := texts[language]
	if m.Test {
		return in["test.title"], in["test.body"]
	}
	var out strings.Builder
	for i, n := range m.Notices {
		line := Say(language, n)
		if i > 0 {
			out.WriteString("\n\n")
		}
		_, _ = fmt.Fprintf(&out, "%s %s\n%s: %s\n%s", marks[n.Moment], line.Title, in["server"], n.ServerName, line.Body)
	}
	if len(m.Notices) == 1 {
		return m.Notices[0].ServerName + ": " + Say(language, m.Notices[0]).Title, out.String()
	}
	return fill(in["many"], map[string]string{"count": fmt.Sprint(len(m.Notices))}), out.String()
}
