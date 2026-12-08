//go:build windows

package main

import (
	"log"

	"golang.org/x/sys/windows/svc"
)

const serviceName = "DeskPilotAgent"

// agentService adapta o agente ao Service Control Manager do Windows.
// Como serviço, o Windows avisa ANTES de desligar (PRESHUTDOWN), com a rede
// ainda no ar — tarefa agendada não recebe esse aviso (confirmado no log).
type agentService struct{ a *agent }

func (s *agentService) Execute(_ []string, r <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	go s.a.run()
	status <- svc.Status{
		State:   svc.Running,
		Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPreShutdown,
	}

	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			status <- c.CurrentStatus
		case svc.PreShutdown, svc.Shutdown:
			// Desligamento/reinício do Windows: o PC vai desligar → reporta OFF
			status <- svc.Status{State: svc.StopPending, WaitHint: 10_000}
			s.a.reportOffForShutdown("desligamento do Windows")
			return false, 0
		case svc.Stop:
			// Serviço parado (reinstalação/remoção): o PC continua ligado,
			// então NÃO reporta OFF. A reinstalação reporta ON ao subir.
			log.Println("serviço parado — PC continua ligado, OFF não reportado")
			status <- svc.Status{State: svc.StopPending}
			return false, 0
		}
	}
	return false, 0
}

// runAsService executa sob o SCM quando iniciado como serviço. Devolve false
// quando rodando no console (debug manual), para seguir o fluxo normal.
func runAsService(a *agent) bool {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return false
	}
	log.Println("executando como serviço do Windows")
	if err := svc.Run(serviceName, &agentService{a: a}); err != nil {
		log.Printf("erro no serviço: %v", err)
	}
	return true
}
