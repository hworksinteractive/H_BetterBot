using System.ComponentModel;
using System.Diagnostics;
using System.Management;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using Microsoft.Win32.SafeHandles;

namespace H_BetterBot;

/// <summary>
/// Erasing a USB stick, the only thing in this app that runs with admin rights. The app starts a second copy of its exe
/// that Windows elevates after asking the user (<see cref="PrepareAsync"/>); that copy checks the disk is still the chosen
/// stick, erases it, puts the install file on it and ends (<see cref="PrepareElevated"/>).
/// </summary>
public static class H_StickEraser
{
    const long MaxPartition = 30L << 30;  // Windows formats FAT32 only up to 32 GB

    public const string Refused = "Windows didn't get permission, so nothing was changed. Choose Erase and prepare again and answer Yes, or format the stick yourself.";
    public const string NotErased = "Windows couldn't finish erasing the stick, so its old files may be gone already. Try again, or format the stick yourself.";
    public const string Gone = "The stick isn't the one you chose anymore (was it taken out?). Choose it again.";

    /// <summary>
    /// Starts the elevated copy and follows its steps through [resultFile]. Returns the drive letter, or throws
    /// <see cref="H_StickException"/> with a sentence for the page.
    /// </summary>
    public static async Task<string> PrepareAsync(H_Stick stick, string zip, string label, string resultFile, Action<H_StickStep> step)
    {
        File.Delete(resultFile);
        static string Hex(string s) => Convert.ToHexString(Encoding.UTF8.GetBytes(s));
        // quoted: a stick without a name (or an id) gives an empty value, which unquoted would vanish and shift every later argument
        var args = $"--prepare-stick {stick.Number} --stick-id \"{Hex(stick.Id)}\" --stick-size {stick.Size} --label \"{Hex(label)}\" " +
                   $"--zip \"{zip}\" --zip-sha {H_UsbStick.ZipSha256} --result \"{resultFile}\"";
        Process process;
        try
        {
            // Windows' permission prompt holds this call until it's answered: off the window's thread, so the app keeps drawing
            process = await Task.Run(() => Process.Start(new ProcessStartInfo(Environment.ProcessPath!, args) { UseShellExecute = true, Verb = "runas", WindowStyle = ProcessWindowStyle.Hidden })!);
        }
        catch (Win32Exception e) when (e.NativeErrorCode == 1223)
        {
            throw new H_StickException(Refused);
        }
        catch (Win32Exception)
        {
            throw new H_StickException("Windows couldn't start the part of the app that erases the stick. Try again, or format the stick yourself.");
        }
        using (process)
        {
            var seen = 0;
            var end = DateTime.UtcNow.AddMinutes(8); // longer than the copy's own limits, so it says itself what went wrong
            while (true)
            {
                var exited = process.HasExited;
                foreach (var line in ReadLines(resultFile).Skip(seen))
                {
                    seen++;
                    var m = JsonDocument.Parse(line).RootElement;
                    if (m.TryGetProperty("step", out var s) && Enum.TryParse<H_StickStep>(s.GetString(), ignoreCase: true, out var at)) step(at);
                    if (m.TryGetProperty("error", out var err)) throw new H_StickException(err.GetString() ?? "The stick couldn't be prepared.");
                    if (m.TryGetProperty("letter", out var letter)) return letter.GetString() ?? "";
                }
                if (exited) throw new H_StickException("The stick couldn't be prepared. Try again, or try another stick.");
                if (DateTime.UtcNow > end) throw new H_StickException("Preparing the stick took too long. Take it out, plug it in again and try again.");
                await Task.Delay(300);
            }
        }
    }

    /// <summary>The lines written so far; one still being written comes with the next look.</summary>
    static List<string> ReadLines(string path)
    {
        try
        {
            using var f = new FileStream(path, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete);
            using var r = new StreamReader(f);
            return r.ReadToEnd().Split('\n')[..^1].Select(l => l.Trim()).Where(l => l.Length > 0).ToList();
        }
        catch (IOException) { return []; } // not there yet
    }

    /// <summary>
    /// The name a stick keeps through the erase: its own, as far as FAT32 allows (11 characters, no . , ; : + = [ ] etc.).
    /// A stick with no name stays without one.
    /// </summary>
    public static string FatLabel(string label)
    {
        var kept = new string(label.ToUpperInvariant().Where(c => c >= ' ' && !"*?/\\|.,;:+=[]<>\"".Contains(c)).ToArray()).Trim();
        return kept.Length > 11 ? kept[..11].TrimEnd() : kept;
    }

    static readonly JsonSerializerOptions ResultJson = new() { Converters = { new JsonStringEnumConverter(JsonNamingPolicy.CamelCase) } };

    /// <summary>
    /// The elevated copy: H_BetterBot.exe --prepare-stick N --stick-id HEX --stick-size BYTES --label HEX --zip PATH --zip-sha HEX
    /// --result FILE [--dry-run]. --zip-sha is the checksum the app took the file with: the copy checks the file against it.
    /// Checks that disk N is still that USB stick (its id and size, not the boot or system disk), erases it with diskpart
    /// (MBR, one FAT32 partition), copies the install file into developer\ and checks the copy. Steps and the outcome go
    /// to the result file, one JSON line each. --dry-run checks the disk and writes the plan, and changes nothing.
    /// </summary>
    public static int PrepareElevated(string[] args)
    {
        string Arg(string name) { var i = Array.IndexOf(args, name); return i >= 0 && i + 1 < args.Length ? args[i + 1] : ""; }
        var result = Arg("--result");
        void Write(object o) => File.AppendAllText(result, JsonSerializer.Serialize(o, ResultJson) + "\n");
        try
        {
            var number = int.Parse(Arg("--prepare-stick"));
            var id = Encoding.UTF8.GetString(Convert.FromHexString(Arg("--stick-id")));
            var size = long.Parse(Arg("--stick-size"));
            var label = FatLabel(Encoding.UTF8.GetString(Convert.FromHexString(Arg("--label"))));
            var zip = Arg("--zip");

            CheckStick(number, id, size);
            H_UsbStick.Use(zip);
            if (H_UsbStick.ZipSha256 != Arg("--zip-sha")) throw new H_StickException("The install file changed on this PC before it reached the stick. Try again.");

            var script = $"select disk {number}\nclean\nconvert mbr\ncreate partition primary{(size > MaxPartition + (1L << 30) ? $" size={MaxPartition >> 20}" : "")}\n" +
                         $"format fs=fat32 quick{(label.Length > 0 ? $" label=\"{label}\"" : "")}\nassign\n";
            if (args.Contains("--dry-run"))
            {
                Write(new { plan = script, disk = number });
                return 0;
            }

            Write(new { step = H_StickStep.Erase });
            Erase(number, id, size, script, said => Write(new { retry = said }));
            var letter = NewLetter(number);

            Write(new { step = H_StickStep.Copy });
            var copy = H_UsbStick.WriteZip(letter + @":\", zip);
            Write(new { step = H_StickStep.Check });
            if (!H_UsbStick.IsTheZip(copy)) throw new H_StickException(H_UsbStick.FaultyCopy);
            H_UsbStick.TidyForRobot(letter + @":\");
            Write(new { letter = letter.ToString() });
            return 0;
        }
        catch (H_StickException e)
        {
            Write(new { error = e.Message, detail = e.InnerException?.Message });
            return 2;
        }
        catch (Exception e)
        {
            if (result.Length > 0) Write(new { error = "The stick couldn't be prepared. Try again, or try another stick.", detail = e.Message });
            return 1;
        }
    }

    /// <summary>Throws unless disk [number] is still the chosen stick and can be erased.</summary>
    static void CheckStick(int number, string id, long size)
    {
        foreach (ManagementObject d in H_UsbStick.Query($"SELECT Number, UniqueId, Size, BusType, IsBoot, IsSystem, IsReadOnly FROM MSFT_Disk WHERE Number = {number}"))
        {
            using (d)
            {
                if (d["UniqueId"] as string != id || (long)(ulong)(d["Size"] ?? 0UL) != size || Convert.ToUInt16(d["BusType"]) != H_UsbStick.BusUsb
                    || d["IsBoot"] is true || d["IsSystem"] is true) continue;
                if (size < H_UsbStick.MinSize) throw new H_StickException("There's no stick in it, or the stick is too small.");
                if (d["IsReadOnly"] is true) throw new H_StickException(H_UsbStick.WriteProtected);
                return;
            }
        }
        throw new H_StickException(Gone);
    }

    /// <summary>
    /// Runs diskpart on the stick. A first clean that trips over a volume still going away has removed the partitions
    /// already; a second one finishes ([retrying] gets what the first one said).
    /// </summary>
    static void Erase(int number, string id, long size, string script, Action<string> retrying)
    {
        // in Windows' own Temp folder, under a name nobody can guess: a program without admin rights can't change it there
        var scriptFile = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Windows), "Temp", $"H_BetterBot-{Guid.NewGuid():N}.txt");
        using (var writer = new StreamWriter(new FileStream(scriptFile, FileMode.CreateNew, FileAccess.Write, FileShare.None))) writer.Write(script);
        try
        {
            var (done, said) = RunDiskpart(number, scriptFile);
            if (done) return;
            retrying(said);
            Thread.Sleep(2000);
            CheckStick(number, id, size);
            (done, said) = RunDiskpart(number, scriptFile);
            if (!done) throw new H_StickException(NotErased, new IOException(said));
        }
        finally { File.Delete(scriptFile); }
    }

    /// <summary>Whether diskpart got through the script, and the end of what it said. Throws when it hangs.</summary>
    static (bool Done, string Said) RunDiskpart(int number, string scriptFile)
    {
        foreach (var (mounted, _) in H_UsbStick.Partitions(number))
            if (mounted != '\0') Dismount(mounted);
        using var diskpart = Process.Start(new ProcessStartInfo(Path.Combine(Environment.SystemDirectory, "diskpart.exe"), $"/s \"{scriptFile}\"")
        {
            UseShellExecute = false, CreateNoWindow = true, RedirectStandardOutput = true,
        })!;
        var output = diskpart.StandardOutput.ReadToEndAsync();
        if (!diskpart.WaitForExit(180_000))
        {
            diskpart.Kill();
            throw new H_StickException("Erasing the stick took too long, so it was stopped. Its old files may be gone already. Take the stick out, plug it in again and try again.");
        }
        var said = output.Result;
        return (diskpart.ExitCode == 0, said[^Math.Min(400, said.Length)..]);
    }

    /// <summary>The new partition's drive letter: Windows gives it a moment after diskpart is done.</summary>
    static char NewLetter(int number)
    {
        for (var i = 0; i < 40; i++)
        {
            var letter = H_UsbStick.Partitions(number).Select(p => p.Letter).FirstOrDefault(c => c != '\0');
            if (letter != '\0') return letter;
            Thread.Sleep(250);
        }
        throw new H_StickException("The stick was erased but Windows gave it no drive letter. Take it out, plug it in again and try again.");
    }

    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    static extern SafeFileHandle CreateFile(string name, uint access, uint share, IntPtr security, uint disposition, uint flags, IntPtr template);

    [DllImport("kernel32.dll", SetLastError = true)]
    static extern bool DeviceIoControl(SafeFileHandle device, uint code, IntPtr input, uint inputSize, IntPtr output, uint outputSize, out uint returned, IntPtr overlapped);

    /// <summary>
    /// Windows won't let diskpart zero sectors of a volume that is still mounted ("Access is denied"), which happens whenever
    /// Explorer, the search indexer or a virus scanner has the stick open. Dismounting drops those handles first.
    /// </summary>
    static void Dismount(char letter)
    {
        const uint ReadWrite = 0xC0000000, ShareReadWrite = 3, OpenExisting = 3, LockVolume = 0x00090018, DismountVolume = 0x00090020;
        using var volume = CreateFile($@"\\.\{letter}:", ReadWrite, ShareReadWrite, IntPtr.Zero, OpenExisting, 0, IntPtr.Zero);
        if (!volume.IsInvalid)
        {
            for (var i = 0; i < 10 && !DeviceIoControl(volume, LockVolume, IntPtr.Zero, 0, IntPtr.Zero, 0, out _, IntPtr.Zero); i++) Thread.Sleep(100);
            DeviceIoControl(volume, DismountVolume, IntPtr.Zero, 0, IntPtr.Zero, 0, out _, IntPtr.Zero);
        }
    }
}
