<#
.SYNOPSIS
    Registra la respuesta Ok/No ejecutado de una actividad mediante la API móvil.

.DESCRIPTION
    La app móvil de técnicos no usa el campo `complete` de la API web. Envía
    `POST maintenance/subir-progreso` con las tareas y una respuesta booleana
    en `tasks[].activitys[].replies[]`. Este comando reproduce ese flujo para
    una actividad existente, relee el mantenimiento y verifica la última
    respuesta del usuario.

    Requiere `SIYS_MOBILE_API_URL`, `SIYS_MOBILE_EMAIL` y
    `SIYS_MOBILE_PASSWORD`. Si no existen, usa `SIYS_EMAIL` y
    `SIYS_PASSWORD`. La URL móvil histórica es HTTP; para usarla hay que
    pasar `-AllowHttp` de forma explícita.

.PARAMETER Reply
    $true para "Ok", $false para "No ejecutado".
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$MaintenanceId,
    [string]$TaskId = '',
    [Parameter(Mandatory = $true)][string]$ActivityId,
    [Parameter(Mandatory = $true)][bool]$Reply,
    [string]$ApiUrl = $env:SIYS_MOBILE_API_URL,
    [string]$Email = $env:SIYS_MOBILE_EMAIL,
    [string]$Password = $env:SIYS_MOBILE_PASSWORD,
    [switch]$AllowHttp,
    [switch]$Confirm
)

$ErrorActionPreference = 'Stop'

if (-not $ApiUrl) {
    throw 'Configure SIYS_MOBILE_API_URL con la API móvil, por ejemplo http://143.198.236.253:3200/api.'
}
if (-not $Email) { $Email = $env:SIYS_EMAIL }
if (-not $Password) { $Password = $env:SIYS_PASSWORD }
if (-not $Email -or -not $Password) {
    throw 'Configure SIYS_MOBILE_EMAIL/SIYS_MOBILE_PASSWORD o SIYS_EMAIL/SIYS_PASSWORD.'
}
if ($ApiUrl -notmatch '^https?://') { throw 'SIYS_MOBILE_API_URL debe ser una URL http(s).' }
if ($ApiUrl -notmatch '^https://' -and -not $AllowHttp) {
    throw 'La API móvil no es HTTPS. Repita con -AllowHttp solo si acepta el riesgo de transporte.'
}

$base = $ApiUrl.TrimEnd('/')

function Invoke-Api {
    param([string]$Method, [string]$Path, $Body, [string]$Token)
    $headers = @{}
    if ($Token) { $headers['authentication'] = "Bearer $Token" }
    $params = @{
        Uri         = "$base/$($Path.TrimStart('/'))"
        Method      = $Method
        Headers     = $headers
        TimeoutSec  = 60
        ErrorAction = 'Stop'
    }
    if ($null -ne $Body) {
        $params['Body'] = ($Body | ConvertTo-Json -Depth 30 -Compress)
        $params['ContentType'] = 'application/json'
    }
    Invoke-RestMethod @params
}

$login = Invoke-Api -Method Post -Path 'login' -Body @{ email = $Email; password = $Password }
$token = [string]$login
if (-not $token) { throw 'La API móvil no devolvió un token.' }

$userId = $null
$userName = $null
$parts = $token.Split('.')
if ($parts.Count -ge 2) {
    $payloadPart = $parts[1].Replace('-', '+').Replace('_', '/')
    switch ($payloadPart.Length % 4) {
        2 { $payloadPart += '==' }
        3 { $payloadPart += '=' }
    }
    try {
        $payloadJson = [System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($payloadPart))
        $payloadValue = $payloadJson | ConvertFrom-Json
        $userId = [string]$payloadValue._id
        $userName = [string]$payloadValue.name
    } catch { }
}
if (-not $userId) { throw 'No se pudo resolver el usuario autenticado desde el token móvil.' }

$detail = Invoke-Api -Method Get -Path "maintenance/$MaintenanceId/detail" -Token $token
$tasks = @($detail.tasks)
$targetTask = $null
$targetActivity = $null
foreach ($task in $tasks) {
    $matches = @($task.activitys | Where-Object { [string]$_._id -eq $ActivityId })
    if ($matches.Count -gt 1) { throw "La actividad $ActivityId aparece más de una vez en el mantenimiento." }
    if ($matches.Count -eq 1) {
        $targetTask = $task
        $targetActivity = $matches[0]
        break
    }
}
if ($null -eq $targetActivity) { throw "No se encontró la actividad $ActivityId en el mantenimiento." }
if ($TaskId -and [string]$targetTask._id -ne $TaskId) {
    throw "La actividad $ActivityId pertenece a la tarea $($targetTask._id), no a $TaskId."
}

$replyObject = @{
    user  = @{ _id = $userId; name = $userName }
    reply = [bool]$Reply
    date  = (Get-Date).ToUniversalTime().ToString('o')
}

$newTasks = @()
foreach ($task in $tasks) {
    $taskCopy = $task.PSObject.Copy()
    $activities = @()
    foreach ($activity in @($task.activitys)) {
        $activityCopy = $activity.PSObject.Copy()
        if ([string]$activity._id -eq $ActivityId) {
            $existingReplies = @($activity.replies)
            $activityCopy.replies = @($existingReplies + $replyObject)
        }
        $activities += $activityCopy
    }
    $taskCopy.activitys = $activities
    $newTasks += $taskCopy
}

$payload = @{
    order          = $detail.order
    equipment      = $detail.equipment._id
    start          = $detail.start
    observations   = $detail.observations
    equipmentState = $detail.equipmentState
    tasks          = $newTasks
    quotations     = @()
}

if (-not $Confirm) {
    [pscustomobject]@{
        dryRun        = $true
        maintenanceId = $MaintenanceId
        taskId        = $targetTask._id
        activityId    = $ActivityId
        reply         = [bool]$Reply
        apiUrl        = $base
        message       = 'Simulación: no se envió subir-progreso.'
    } | ConvertTo-Json -Depth 6
    return
}

$result = Invoke-Api -Method Post -Path 'maintenance/subir-progreso' -Body $payload -Token $token
Start-Sleep -Seconds 2
$after = Invoke-Api -Method Get -Path "maintenance/$MaintenanceId/detail" -Token $token
$afterActivity = @()
foreach ($task in @($after.tasks)) {
    $matches = @($task.activitys | Where-Object { [string]$_._id -eq $ActivityId })
    if ($matches.Count -eq 1) { $afterActivity = $matches; break }
}
$lastReply = @($afterActivity[0].replies) | Select-Object -Last 1
$expected = ([bool]$Reply).ToString().ToLower()
$verified = ($null -ne $lastReply) -and (([string]$lastReply.reply).ToLower() -eq $expected)

[pscustomobject]@{
    dryRun        = $false
    maintenanceId = $MaintenanceId
    taskId        = $targetTask._id
    activityId    = $ActivityId
    reply         = [bool]$Reply
    lastReply     = if ($lastReply) { $lastReply.reply } else { $null }
    replies       = @($afterActivity[0].replies).Count
    verified      = [bool]$verified
    status        = if ($verified) { 'applied' } else { 'verification_failed' }
    response      = $result
} | ConvertTo-Json -Depth 6
