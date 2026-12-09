param(
  [Parameter(Mandatory)][string]$Token,
  [Parameter(Mandatory)][string]$Api,
  [switch]$FileLog
)

$ErrorActionPreference = "Stop"

# Mensagens exibidas (Write-Host/Write-Warning) SEM acento: o comando do
# dashboard baixa este script com `irm`, que o lê sem charset e quebra UTF-8
# ("binÃ¡rio"). Comentários podem ter acento — não aparecem na tela.

# Auto-eleva via UAC se não estiver rodando como admin
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  $argList = @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "`"$PSCommandPath`"", "-Token", "`"$Token`"", "-Api", "`"$Api`"")
  if ($FileLog) { $argList += "-FileLog" }
  Start-Process PowerShell -Verb RunAs -ArgumentList $argList
  exit
}
$BinaryName  = "deskpilot-agent.exe"
$InstallDir  = "$env:ProgramFiles\DeskPilot"
$BinaryPath  = "$InstallDir\$BinaryName"
$ServiceName = "DeskPilotAgent"
$TaskName    = "DeskPilotAgent"   # versões antigas (até v0.1.19) rodavam como tarefa agendada

Write-Host "Instalando DeskPilot Agent..."

# Criar diretório de instalação
if (-not (Test-Path $InstallDir)) {
  New-Item -ItemType Directory -Path $InstallDir | Out-Null
}

# Detectar arquitetura
$Arch = if ([System.Environment]::Is64BitOperatingSystem) { "amd64" } else { "386" }
$ZipUrl  = "https://github.com/andre-valadares/deskpilot-agent/releases/latest/download/deskpilot-agent_windows_$Arch.zip"
$TmpZip  = "$env:TEMP\deskpilot-agent.zip"
$TmpDir  = "$env:TEMP\deskpilot-agent-extract"

Write-Host "Baixando binario ($Arch)..."
Invoke-WebRequest -Uri $ZipUrl -OutFile $TmpZip

if (Test-Path $TmpDir) { Remove-Item $TmpDir -Recurse -Force }
Expand-Archive -Path $TmpZip -DestinationPath $TmpDir
# Para o agente em execução antes de substituir o binário: no Windows um .exe
# em uso fica travado e a cópia falha. Seguro na 1ª instalação.
# Migração: versões antigas rodavam como tarefa agendada — remove a tarefa para
# não haver duas instâncias (tarefa + serviço) disputando o WoL.
Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false -ErrorAction SilentlyContinue
Stop-Service -Name $ServiceName -Force -ErrorAction SilentlyContinue
Stop-Process -Name "deskpilot-agent" -Force -ErrorAction SilentlyContinue
Wait-Process -Name "deskpilot-agent" -Timeout 10 -ErrorAction SilentlyContinue

Copy-Item "$TmpDir\deskpilot-agent.exe" -Destination $BinaryPath -Force
Remove-Item $TmpZip, $TmpDir -Recurse -Force

# Salvar configuração
$installArgs = @("--token=$Token", "--api=$Api", "--install")
if ($FileLog) { $installArgs += "--debug" }
& $BinaryPath @installArgs

# Regra de firewall — permite receber WoL (UDP porta 9)
# Regra baseada em porta (não em programa) para garantir recepção de broadcast UDP
Remove-NetFirewallRule -DisplayName "DeskPilot Agent" -ErrorAction SilentlyContinue
New-NetFirewallRule -DisplayName "DeskPilot Agent" -Direction Inbound -Protocol UDP -LocalPort 9 -Action Allow | Out-Null

# Registrar como serviço do Windows (LocalSystem, início automático).
# Como serviço, o Windows avisa o agente ANTES de desligar (PRESHUTDOWN) e ele
# reporta OFF — tarefa agendada não recebe esse aviso.
if (-not (Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)) {
  New-Service -Name $ServiceName -BinaryPathName "`"$BinaryPath`"" `
    -DisplayName "DeskPilot Agent" `
    -Description "Recebe Wake-on-LAN da Alexa e executa comandos do DeskPilot." `
    -StartupType Automatic | Out-Null
} else {
  Set-Service -Name $ServiceName -StartupType Automatic
}

# Pasta do agente no PATH da máquina: permite `deskpilot-agent status/restart/...`
# em qualquer terminal ABERTO DEPOIS da instalação. Idempotente.
$MachinePath = [Environment]::GetEnvironmentVariable("Path", "Machine")
if (($MachinePath -split ";") -notcontains $InstallDir) {
  [Environment]::SetEnvironmentVariable("Path", "$MachinePath;$InstallDir", "Machine")
}
# O PATH da máquina só vale para terminais novos. O comando do dashboard roda
# este script DENTRO da sessão atual, então isto libera o comando já nela.
if (($env:Path -split ";") -notcontains $InstallDir) { $env:Path += ";$InstallDir" }

# Reinicia sozinho se cair: 3 tentativas com 1 min de intervalo (contador zera em 1 dia)
sc.exe failure $ServiceName reset= 86400 actions= restart/60000/restart/60000/restart/60000 | Out-Null

Start-Service -Name $ServiceName

# Versão do binário efetivamente instalado (não da tag pedida): é a que importa
# para depurar. try/catch: falha em ler a versão não deve abortar a instalação.
$Version = try { (& $BinaryPath --version) } catch { "" }

# Só avisa (não altera): com a Inicialização Rápida ativa, "desligar" vira
# hibernação — o WoL tende a falhar e o aviso de desligamento não chega.
$PowerKey = "HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Power"
$Power = Get-ItemProperty -Path $PowerKey -ErrorAction SilentlyContinue
if ($Power -and $Power.HiberbootEnabled -eq 1 -and $Power.HibernateEnabled -ne 0) {
  Write-Warning "A Inicializacao Rapida esta ativa. Desative em: Painel de Controle > Opcoes de Energia > Escolher a funcao dos botoes de energia > desmarcar 'Ligar inicializacao rapida'. Verifique com: powercfg /a"
}

Write-Host "DeskPilot Agent $Version instalado como servico e em execucao. Inicia automaticamente com o Windows."
Write-Host "Manutencao (PowerShell como Admin): deskpilot-agent status | restart | debug on/off | log | upgrade"
