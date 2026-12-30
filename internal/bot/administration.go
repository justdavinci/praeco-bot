package bot

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const AdministrationCommand = "!$epistula"

func sendAdministration(ctx context.Context, sender updates.Sender, args string, m Message, actor Participant, zone *time.Location, reply func(string)) {
	if sender == nil {
		reply("O canal de comunicação com a Administração ainda não foi configurado.")
		return
	}
	category, body := "Mensagem", strings.TrimSpace(args)
	if first,rest,ok:=strings.Cut(body,"|");ok {
		switch strings.ToLower(strings.TrimSpace(first)) {
		case "sugestão", "sugestao": category="Sugestão"
		case "proposta": category="Proposta"
		case "mensagem": category="Mensagem"
		case "dúvida", "duvida": category="Dúvida"
		case "relato": category="Relato"
		default: reply("Categorias: sugestão, proposta, mensagem, dúvida ou relato.");return
		}
		body=strings.TrimSpace(rest)
	}
	if body=="" || utf8.RuneCountInString(body)>1500 {
		reply("Uso: !$epistula sugestão | sua mensagem\nOu: !$epistula sua mensagem\nLimite: 1.500 caracteres. Para maior discrição, envie no privado do bot.")
		return
	}
	name:=ledger.Clean(actor.Name,80)
	if name=="" {name=ledger.Clean(m.PushName,80)}
	if name=="" {name="Membro verificado"}
	if zone==nil {zone=time.UTC}
	at:=m.ReceivedAt
	if at.IsZero() {at=time.Now()}
	origin:="Grupo da comunidade"
	if m.Private {origin="Conversa privada com o bot"}
	ref:=strings.ToUpper(ledger.Fingerprint(m.Chat+"\x00"+m.ID)[:16])
	text:=fmt.Sprintf("📜 *EPISTULA — COMUNICAÇÃO À ADMINISTRAÇÃO*\n\n*Categoria:* %s\n*Remetente:* %s\n*Origem:* %s\n*Data:* %s\n*Registro:* E-%s\n\n%s",category,name,origin,at.In(zone).Format("02/01/2006 15:04"),ref,body)
	if err:=sender.Send(ctx,text,"3EB0"+ref);err!=nil {
		reply("Não foi possível confirmar a entrega à Administração. Tente novamente mais tarde.")
		return
	}
	reply("✅ *EPISTULA TRADITA*\nSua mensagem foi encaminhada à Administração.\nRegistro: E-"+ref)
}
