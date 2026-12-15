param([string]$Image, [switch]$Remove, [string]$Detach, [string]$Restore)
$ErrorActionPreference = 'Stop'
if ($Remove) {
    if ((Get-DiskImage -ImagePath $Image).Attached) {
        Dismount-DiskImage -ImagePath $Image | Out-Null
    }
    exit
}
if ($Detach -or $Restore) {
    $Disk = Get-DiskImage -ImagePath $Image | Get-Disk
    if ($Disk.IsSystem -or $Disk.IsBoot) { throw 'Unexpected disk' }
    $Partition = Get-Partition -DiskNumber $Disk.Number -PartitionNumber 1
    if ($Detach) {
        if ($Partition.DriveLetter -ne $Detach) { throw 'Unexpected drive' }
        $Partition | Remove-PartitionAccessPath -AccessPath "${Detach}:\"
    } else {
        $Partition | Add-PartitionAccessPath -AccessPath "${Restore}:\"
    }
    exit
}
if (Test-Path -LiteralPath $Image) { throw 'Expected a new disk image' }
$Commands = [System.IO.Path]::ChangeExtension($Image, '.txt')
Set-Content -Path $Commands -Encoding ascii -Value "create vdisk file=`"$Image`" maximum=128 type=expandable"
diskpart /s $Commands | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Cannot create disposable disk' }
# A VHD also checks its device security descriptor before NTFS permissions.
$Sid = [regex]::Match((sc.exe showsid Cohesion | Out-String), 'S-1-5-80-([0-9]+-){4}[0-9]+').Value
if (!$Sid) { throw 'Missing service SID' }
Set-Content -Path $Commands -Encoding ascii -Value @(
    "select vdisk file=`"$Image`""
    "attach vdisk sd=`"D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GR;;;$Sid)`""
)
diskpart /s $Commands | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Cannot attach disposable disk' }
$Disk = Get-DiskImage -ImagePath $Image | Get-Disk
if ($Disk.PartitionStyle -ne 'RAW' -or $Disk.IsBoot -or $Disk.IsSystem) { throw 'Unexpected disk' }
$Volume = $Disk | Initialize-Disk -PartitionStyle MBR -PassThru |
    New-Partition -UseMaximumSize -AssignDriveLetter |
    Format-Volume -FileSystem NTFS -Confirm:$false
$Volume.DriveLetter
