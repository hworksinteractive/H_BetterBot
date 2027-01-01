using System.Management;
using System.Runtime.InteropServices;
using System.Text;

namespace H_BetterBot;

/// <summary>
/// A USB stick Windows sees. [Ready]: it already holds exactly the robot's install file. [Style] is "MBR", "GPT" or "" (no
/// partition table), [PartSize] the size of its first partition, [Clean] true when nothing is on it but developer\ with at most
/// the install file, [Extra] the names of what else is on it. [Key] tells two sticks apart even when cheap sticks share one id.
/// </summary>
public sealed record H_Stick(string Id, int Number, string Name, long Size, string[] Letters, string Label, long Used, bool Empty, bool Ready, string? Problem,
    string Style, int Parts, long PartSize, string Format, bool Clean, string[] Extra)
{
    public string Key => $"{Number}:{Id}";

    /// <summary>What the robot's installer reads: MBR, one FAT32 partition with a drive letter, nothing else on it.</summary>
    public bool FitsTheRobot => Style == "MBR" && Parts == 1 && Letters.Length == 1 && Format == "FAT32" && Clean;
}

/// <summary>The steps of getting a stick ready. The elevated copy (H_StickEraser) reports the same ones.</summary>
public enum H_StickStep { Permission, Erase, Copy, Check, Done }

/// <summary>
/// The USB stick for the robot's first install: MBR, one FAT32 partition, and in it only developer\develop-tools-hbetterbot.zip
/// (the layout the robot's installer reads). This finds the sticks, copies the install file and lets Windows go of the
/// stick again, all without admin rights. Erasing is in H_StickEraser.
/// </summary>
public static class H_UsbStick
{
    /// <summary>
    /// The install file on the stick. The robot's installer takes the one developer\develop-tools-*.zip it finds there; an
    /// older one (an earlier install file) is replaced.
    /// </summary>
    public const string ZipName = "develop-tools-hbetterbot.zip";

    /// <summary>The checksum of the install file sticks get (<see cref="Use"/>); null until the app has one.</summary>
    public static string? ZipSha256 { get; private set; }

    /// <summary>From now on sticks get the install file at [path].</summary>
    public static void Use(string path) => ZipSha256 = H_Download.Sha256(path);

    /// <summary>
    /// The install file this app carries: the robot program and page of its own release, put in by the release build.
    /// Null in a build made without it (development).
    /// </summary>
    public static byte[]? CarriedZip()
    {
        using var stream = typeof(H_UsbStick).Assembly.GetManifestResourceStream(ZipName);
        if (stream == null) return null;
        using var copy = new MemoryStream();
        stream.CopyTo(copy);
        return copy.ToArray();
    }

    static bool IsInstallFile(string name) =>
        name.StartsWith("develop-tools-", StringComparison.OrdinalIgnoreCase) && name.EndsWith(".zip", StringComparison.OrdinalIgnoreCase);

    public const long MinSize = 64L << 20;
    public const ushort BusUsb = 7;
    public const string WriteProtected = "This stick is write-protected. Slide its lock switch, if it has one, or use another stick.";

    static ManagementScope Scope() => new(@"\\.\root\Microsoft\Windows\Storage");

    /// <summary>Asks Windows about its disks. No admin needed.</summary>
    public static ManagementObjectCollection Query(string wql) => new ManagementObjectSearcher(Scope(), new ObjectQuery(wql)).Get();

    /// <summary>USB disks with something in them (a card reader without a card is left out). Never the boot or system disk.</summary>
    public static List<H_Stick> List()
    {
        var sticks = new List<H_Stick>();
        foreach (ManagementObject d in Query("SELECT Number, UniqueId, FriendlyName, Size, BusType, IsBoot, IsSystem, IsReadOnly, PartitionStyle FROM MSFT_Disk"))
        {
            using (d)
            {
                var size = (long)(ulong)(d["Size"] ?? 0UL);
                if (Convert.ToUInt16(d["BusType"]) != BusUsb || size == 0 || d["IsBoot"] is true || d["IsSystem"] is true) continue;
                var number = (int)(uint)d["Number"];
                var parts = Partitions(number);
                var letters = parts.Where(p => p.Letter != '\0').Select(p => p.Letter.ToString()).ToArray();
                var (label, used, empty, format) = Contents(letters);
                var style = Convert.ToUInt16(d["PartitionStyle"]) switch { 1 => "MBR", 2 => "GPT", _ => "" };
                var extra = letters.Length == 1 ? ExtraEntries(letters[0] + @":\") : null;
                var clean = extra is { Count: 0 };
                var ready = style == "MBR" && parts.Count == 1 && letters.Length == 1 && format == "FAT32" && HoldsOnlyTheZip(letters[0] + @":\");
                var problem = d["IsReadOnly"] is true ? WriteProtected
                    : size < MinSize ? "This stick is too small." : null;
                sticks.Add(new H_Stick(d["UniqueId"] as string ?? $"disk{number}", number, ((d["FriendlyName"] as string) ?? "USB stick").Trim(),
                    size, letters, label, used, empty, ready && problem == null, problem, style, parts.Count, parts.Count > 0 ? parts[0].Size : 0, format, clean,
                    extra?.ToArray() ?? []));
            }
        }
        return sticks.OrderBy(s => s.Number).ToList();
    }

    public static List<(char Letter, long Size)> Partitions(int disk)
    {
        var list = new List<(char, long)>();
        foreach (ManagementObject p in Query($"SELECT DriveLetter, Size FROM MSFT_Partition WHERE DiskNumber = {disk}"))
            using (p) list.Add((p["DriveLetter"] is char c ? c : '\0', (long)(ulong)(p["Size"] ?? 0UL)));
        return list;
    }

    /// <summary>What is on the stick, for the warning: its name, the space used, whether it holds any file.</summary>
    static (string Label, long Used, bool Empty, string Format) Contents(string[] letters)
    {
        string label = "", format = "";
        long used = 0;
        var empty = true;
        foreach (var l in letters)
        {
            try
            {
                var drive = new DriveInfo(l);
                if (!drive.IsReady) continue;
                if (label.Length == 0) label = drive.VolumeLabel;
                if (format.Length == 0) format = drive.DriveFormat;
                used += drive.TotalSize - drive.TotalFreeSpace;
                if (Entries(drive.RootDirectory.FullName).Any()) empty = false;
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException) { }
        }
        return (label, used, empty, format);
    }

    // Windows' own folders on any stick it has written to: the checks look past them, TidyForRobot removes them
    static readonly string[] WindowsFolders = ["System Volume Information", "$RECYCLE.BIN"];

    /// <summary>
    /// Removes Windows' own folders from a prepared stick right before it goes to the robot: the robot's installer may skip
    /// a stick with other folders on it. Only on a stick that holds the install file and nothing else; no admin needed.
    /// Windows puts the folder back when the stick is plugged into a PC again.
    /// </summary>
    public static void TidyForRobot(string root)
    {
        try
        {
            if (!File.Exists(Path.Combine(root, "developer", ZipName)) || !OnlyRobotFiles(root)) return;
            foreach (var name in WindowsFolders)
            {
                var folder = Path.Combine(root, name);
                if (!Directory.Exists(folder)) continue;
                foreach (var f in Directory.EnumerateFiles(folder, "*", SearchOption.AllDirectories)) File.SetAttributes(f, FileAttributes.Normal);
                new DirectoryInfo(folder) { Attributes = FileAttributes.Directory }.Delete(true);
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException) { }
    }

    /// <summary>What is on the stick but Windows' own folders.</summary>
    public static IEnumerable<string> Entries(string root) =>
        Directory.EnumerateFileSystemEntries(root).Where(e => !WindowsFolders.Contains(Path.GetFileName(e), StringComparer.OrdinalIgnoreCase));

    /// <summary>
    /// What is on the stick besides developer\ holding at most an install file (ours or an older one: it gets replaced), hidden
    /// files included. Null when the stick can't be read.
    /// </summary>
    public static List<string>? ExtraEntries(string root)
    {
        try
        {
            var extra = new List<string>();
            foreach (var e in Entries(root))
            {
                var name = Path.GetFileName(e);
                if (!name.Equals("developer", StringComparison.OrdinalIgnoreCase) || !Directory.Exists(e)) extra.Add(name);
                else extra.AddRange(Directory.EnumerateFileSystemEntries(e).Select(Path.GetFileName).OfType<string>()
                    .Where(n => !IsInstallFile(n) || Directory.Exists(Path.Combine(e, n))).Select(n => @"developer\" + n));
            }
            return extra;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException) { return null; }
    }

    public static bool OnlyRobotFiles(string root) => ExtraEntries(root) is { Count: 0 };

    /// <summary>
    /// Copy only, for a stick the user formatted: the install file into developer\, then the copy checked. Needs no admin
    /// rights and erases nothing, so it refuses a stick that holds anything else.
    /// </summary>
    public static async Task CopyAsync(string root, string zip, Action<H_StickStep> step)
    {
        if (!await Task.Run(() => OnlyRobotFiles(root)))
            throw new H_StickException("There are other files on the stick now. Move them off it first: the robot wants only its own file there.");
        step(H_StickStep.Copy);
        var copy = await Task.Run(() => WriteZip(root, zip));
        step(H_StickStep.Check);
        if (!await Task.Run(() => IsTheZip(copy))) throw new H_StickException(FaultyCopy);
        await Task.Run(() => TidyForRobot(root));
    }

    /// <summary>Puts the install file into developer\ on the stick, past Windows' cache, and returns its path there.</summary>
    public static string WriteZip(string root, string zip)
    {
        var folder = Directory.CreateDirectory(Path.Combine(root, "developer")).FullName;
        // the robot's installer wants one file there: an older install file goes
        foreach (var old in Directory.EnumerateFiles(folder).Where(f => IsInstallFile(Path.GetFileName(f)) && !Path.GetFileName(f).Equals(ZipName, StringComparison.OrdinalIgnoreCase)))
            File.Delete(old);
        var file = Path.Combine(folder, ZipName);
        using var from = File.OpenRead(zip);
        using var to = new FileStream(file, FileMode.Create, FileAccess.Write, FileShare.None, 1 << 16, FileOptions.WriteThrough);
        from.CopyTo(to);
        to.Flush(true);
        return file;
    }

    /// <summary>Whether [file] holds the install file, read again from the start.</summary>
    public static bool IsTheZip(string file) => ZipSha256 != null && H_Download.Sha256(file) == ZipSha256;

    public const string FaultyCopy = "The copy on the stick isn't right. The stick may be faulty: try again, or try another stick.";

    /// <summary>The root holds only developer\, and developer\ only the install file with the right checksum.</summary>
    public static bool HoldsOnlyTheZip(string root)
    {
        try
        {
            var top = Entries(root).ToList();
            var dev = Path.Combine(root, "developer");
            if (top.Count != 1 || !Directory.Exists(dev)) return false;
            var files = Directory.EnumerateFileSystemEntries(dev).ToList();
            var zip = Path.Combine(dev, ZipName);
            return ZipSha256 != null && files.Count == 1 && File.Exists(zip) && KnownSha256(zip) == ZipSha256;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException) { return false; }
    }

    [DllImport("cfgmgr32.dll", CharSet = CharSet.Unicode)]
    static extern int CM_Locate_DevNodeW(out uint node, string deviceId, uint flags);

    [DllImport("cfgmgr32.dll")]
    static extern int CM_Get_Parent(out uint parent, uint node, uint flags);

    [DllImport("cfgmgr32.dll")]
    static extern int CM_Get_Child(out uint child, uint node, uint flags);

    [DllImport("cfgmgr32.dll")]
    static extern int CM_Get_Sibling(out uint sibling, uint node, uint flags);

    [DllImport("cfgmgr32.dll", CharSet = CharSet.Unicode)]
    static extern int CM_Get_Device_IDW(uint node, StringBuilder id, int length, uint flags);

    [DllImport("cfgmgr32.dll")]
    static extern int CM_Get_DevNode_Registry_PropertyW(uint node, uint property, out uint type, out uint value, ref uint length, uint flags);

    [DllImport("cfgmgr32.dll", CharSet = CharSet.Unicode)]
    static extern int CM_Request_Device_EjectW(uint node, out int vetoType, StringBuilder vetoName, int length, uint flags);

    /// <summary>
    /// The USB device a stick's disk sits on, for <see cref="Eject"/>: only while the disk is still that stick, only a device
    /// Windows calls removable (a card reader built into the PC is never switched off) and only one that holds this disk
    /// alone (a reader with more slots keeps its other cards). Null when there is none.
    /// </summary>
    public static (uint Node, string Id)? EjectTarget(H_Stick stick)
    {
        const uint Capabilities = 0x10, Removable = 0x4;  // CM_DRP_CAPABILITIES, CM_DEVCAP_REMOVABLE
        try
        {
            var same = false;
            foreach (ManagementObject d in Query($"SELECT Number, UniqueId, BusType FROM MSFT_Disk WHERE Number = {stick.Number}"))
                using (d) same |= d["UniqueId"] as string == stick.Id && Convert.ToUInt16(d["BusType"]) == BusUsb;
            string? pnp = null;
            if (same)
                using (var search = new ManagementObjectSearcher($"SELECT PNPDeviceID FROM Win32_DiskDrive WHERE Index = {stick.Number}"))
                    foreach (ManagementObject d in search.Get())
                        using (d) pnp = d["PNPDeviceID"] as string;
            if (pnp == null || CM_Locate_DevNodeW(out var disk, pnp, 0) != 0 || CM_Get_Parent(out var usb, disk, 0) != 0) return null;
            if (CM_Get_Child(out var first, usb, 0) != 0 || first != disk || CM_Get_Sibling(out _, first, 0) == 0) return null;
            var id = new StringBuilder(400);
            uint size = 4;
            if (CM_Get_Device_IDW(usb, id, id.Capacity, 0) != 0 || CM_Get_DevNode_Registry_PropertyW(usb, Capabilities, out _, out var caps, ref size, 0) != 0) return null;
            return id.ToString().StartsWith(@"USB\", StringComparison.OrdinalIgnoreCase) && (caps & Removable) != 0 ? (usb, id.ToString()) : null;
        }
        catch (Exception e) when (e is ManagementException or COMException or UnauthorizedAccessException) { return null; }
    }

    /// <summary>
    /// Lets Windows go of a prepared stick, as Eject does in Explorer: nothing more is written to it (System Volume
    /// Information included) and it's safe to pull. No admin needed. Held while a window or a program still has it open.
    /// </summary>
    public static H_EjectState Eject(H_Stick stick)
    {
        if (EjectTarget(stick) is not { } target) return H_EjectState.Cannot;
        var veto = new StringBuilder(260);
        return CM_Request_Device_EjectW(target.Node, out var why, veto, veto.Capacity, 0) == 0 && why == 0 ? H_EjectState.Out : H_EjectState.Held;
    }

    static readonly Dictionary<string, (long Size, DateTime Time, string Hash)> hashes = [];

    /// <summary>The checksum of a file on a stick, read once: the list looks every two seconds.</summary>
    static string KnownSha256(string path)
    {
        var info = new FileInfo(path);
        if (hashes.TryGetValue(path, out var known) && known.Size == info.Length && known.Time == info.LastWriteTimeUtc) return known.Hash;
        var hash = H_Download.Sha256(path);
        hashes[path] = (info.Length, info.LastWriteTimeUtc, hash);
        return hash;
    }
}

/// <summary>Thrown when a stick can't be prepared; Message is a sentence for the page.</summary>
public sealed class H_StickException(string message, Exception? inner = null) : Exception(message, inner);
