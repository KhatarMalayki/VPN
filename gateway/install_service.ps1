param(
    [string]$ExePath = "C:\\Program Files\\OverlayVPN\\gateway.exe",
    [string]$ConfigPath = "C:\\Program Files\\OverlayVPN\\gateway-siteA.json",
    [string]$ServiceName = "OverlayGateway"
)

$binPath = '"' + $ExePath + '" -config "' + $ConfigPath + '"'
New-Service -Name $ServiceName -BinaryPathName $binPath -DisplayName $ServiceName -StartupType Automatic
Start-Service -Name $ServiceName
