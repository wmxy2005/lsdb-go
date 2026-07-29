param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$Path
)

Set-Location -LiteralPath $Path
Get-ChildItem
