param(
    [string]$ExePath = "C:\\Program Files\\OverlayVPN\\client.exe",
    [string]$ConfigPath = "C:\\Program Files\\OverlayVPN\\client-example.json",
    [string]$ServiceName = "OverlayClient"
)

$binPath = '"' + $ExePath + '" -config "' + $ConfigPath + '"'
New-Service -Name $ServiceName -BinaryPathName $binPath -DisplayName $ServiceName -StartupType Automatic
Start-Service -Name $ServiceName
