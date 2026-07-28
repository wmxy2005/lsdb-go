param(
    [Parameter(Mandatory = $true)]
    [string]$Base,
    [string]$Category = "",
    [Parameter(Mandatory = $true)]
    [string]$Item
)

$scriptPath = 'D:\src\lsdb-from\download_media_item.ps1'
$invokeArgs = @('-CondaEnv', 'base', '--base', $Base)
if ($Category -ne '') {
    $invokeArgs += @('--category', $Category)
}
$invokeArgs += @('--item', $Item)
& $scriptPath @invokeArgs
