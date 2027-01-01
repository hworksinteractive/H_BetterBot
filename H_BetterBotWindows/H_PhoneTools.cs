using System.ComponentModel;
using System.Diagnostics;
using System.IO.Compression;
using System.Net.NetworkInformation;
using System.Text;
using System.Text.RegularExpressions;

namespace H_BetterBot;

/// <summary>
/// A phone adb can see. On Wi-Fi one phone often comes through more than one link (the one adb found by itself, and an
/// address typed by hand): <see cref="Id"/> is the phone's own serial number, the same on every link, <see cref="Serial"/>
/// the link the app uses and <see cref="Links"/> all of them. <see cref="Name"/> is the name set on the phone, if any.
/// </summary>
public sealed record H_Phone(string Serial, string Model, bool Wifi, string State, string Id, string Name, IReadOnlyList<string> Links)
{
    /// <summary>"device" = ready; "unauthorized" = waiting for Allow on the phone; "offline" = still connecting.</summary>
    public bool Ready => State == "device";
}

/// <summary>Thrown for a failed adb call; Message is already in plain words.</summary>
public sealed class H_PhoneException(string message) : Exception(message);

/// <summary>
/// Talks to phones through Google's Android platform tools (adb). They are downloaded from Google on first use, only after
/// the user agreed, into the app's own folder. The adb server port comes from the settings, so another adb on this PC
/// can keep its own.
/// </summary>
public sealed class H_PhoneTools(int port)
{
    public const string AppPackage = "com.hworks.hbetterbot";
    const string GoogleZip = "https://dl.google.com/android/repository/platform-tools-latest-windows.zip";

    public static string Folder => Path.Combine(H_AppSettings.Folder, "platform-tools");
    static string Adb => Path.Combine(Folder, "adb.exe");

    public static bool Ready => File.Exists(Adb);

    /// <summary>Downloads and unpacks the platform tools from Google.</summary>
    public static async Task DownloadAsync(IProgress<double>? progress = null)
    {
        var zip = Path.Combine(H_AppSettings.Folder, "platform-tools.zip");
        await H_Download.FileAsync(GoogleZip, zip, sha256: null, progress);
        await Task.Run(() => Unpack(zip));
    }

    static void Unpack(string zip)
    {
        // the zip holds one "platform-tools" folder
        var staging = Path.Combine(H_AppSettings.Folder, "platform-tools.new");
        if (Directory.Exists(staging)) Directory.Delete(staging, recursive: true);
        ZipFile.ExtractToDirectory(zip, staging);
        var unpacked = Path.Combine(staging, "platform-tools");
        if (!File.Exists(Path.Combine(unpacked, "adb.exe"))) throw new InvalidDataException("Google's download had no adb.exe in it.");
        if (Directory.Exists(Folder)) Directory.Delete(Folder, recursive: true);
        Directory.Move(unpacked, Folder);
        Directory.Delete(staging, recursive: true);
        File.Delete(zip);
    }

    /// <summary>VR headsets left out of the last list (the phone app isn't for them), so the page can say why.</summary>
    public int HeadsetsLeftOut { get; private set; }

    // Meta Quest (Quest, Quest 2, 3, 3S, Pro) and Pico headsets, by the model / product adb lists: they are left out before
    // anything is asked of them, so a headset on the same adb is never sent a command. "panther" is the Pixel 7 too.
    static readonly string[] HeadsetProducts = ["monterey", "hollywood", "seacliff", "eureka", "panther"];

    /// <summary>
    /// Reads `adb devices -l`: each phone link as serial, model ("Android phone" when adb doesn't say yet) and state, and
    /// how many kinds of headset were left out (a headset on a cable and over Wi-Fi counts once).
    /// </summary>
    internal static (List<(string Serial, string Model, string State)> Phones, int Headsets) ParseDevices(string output)
    {
        var phones = new List<(string, string, string)>();
        var headsets = new HashSet<string>();
        foreach (var line in output.Split('\n').SkipWhile(l => !l.StartsWith("List of devices")).Skip(1))
        {
            var parts = line.Trim().Split(' ', StringSplitOptions.RemoveEmptyEntries);
            if (parts.Length < 2) continue;
            var product = parts.FirstOrDefault(p => p.StartsWith("product:"))?["product:".Length..] ?? "";
            var model = parts.FirstOrDefault(p => p.StartsWith("model:"))?["model:".Length..] ?? "";
            if (model.StartsWith("Quest", StringComparison.OrdinalIgnoreCase) || model.StartsWith("Pico", StringComparison.OrdinalIgnoreCase) ||
                (HeadsetProducts.Contains(product, StringComparer.OrdinalIgnoreCase) && !model.StartsWith("Pixel", StringComparison.OrdinalIgnoreCase)))
                headsets.Add(product + "/" + model);
            else
                phones.Add((parts[0], model.Length > 0 ? model.Replace('_', ' ') : "Android phone", parts[1]));
        }
        return (phones, headsets.Count);
    }

    /// <summary>Every phone once, however many links it comes through.</summary>
    public async Task<List<H_Phone>> PhonesAsync()
    {
        var answer = await RunAsync(["devices", "-l"], 15);
        var (found, headsets) = ParseDevices(answer.Output);
        var links = new List<H_Phone>();
        foreach (var (serial, model, state) in found)
        {
            var (id, name) = state == "device" ? await IdentityAsync(serial) : (serial, "");
            links.Add(new H_Phone(serial, model, IsWifiLink(serial), state, id, name, [serial]));
        }
        HeadsetsLeftOut = headsets;
        // the link to use: a ready one, then a cable, then the one adb found by itself, then a typed address
        return links.GroupBy(l => l.Id).Select(g =>
        {
            var best = g.OrderBy(l => l.Ready ? 0 : 1).ThenBy(l => !l.Wifi ? 0 : l.Serial.Contains("._adb-tls-connect.") ? 1 : 2).First();
            return best with { Links = g.Select(l => l.Serial).ToList() };
        }).ToList();
    }

    /// <summary>"192.168.1.30:37099" (typed or saved) or "adb-…._adb-tls-connect._tcp" (found by adb); a cable link is a plain serial.</summary>
    public static bool IsWifiLink(string serial) => serial.Contains(':') || serial.Contains("._adb-tls-connect.");

    readonly Dictionary<string, (string Id, string Name)> identities = [];

    /// <summary>The phone's own serial number and the name set on it, read once per link.</summary>
    async Task<(string Id, string Name)> IdentityAsync(string serial)
    {
        if (identities.TryGetValue(serial, out var known)) return known;
        var answer = await RunAsync(["-s", serial, "shell", "getprop ro.serialno; settings get global device_name"], 15);
        var lines = answer.Output.Split('\n').Select(l => l.Trim()).ToArray();
        var id = lines.Length > 0 && lines[0].Length > 0 ? lines[0] : serial;
        var name = lines.Length > 1 && lines[1].Length > 0 && lines[1] != "null" ? lines[1] : "";
        if (answer.Code == 0 && id != serial) identities[serial] = (id, name);
        return (id, name);
    }

    /// <summary>Drops Wi-Fi links. adb finds a paired phone again by itself while Wireless debugging is on.</summary>
    public async Task DisconnectAsync(IEnumerable<string> links)
    {
        foreach (var link in links) await RunAsync(["disconnect", link], 15);
    }

    /// <summary>The version of H Better Bot on the phone, or null when it isn't installed.</summary>
    public async Task<string?> InstalledVersionAsync(string serial)
    {
        var answer = await RunAsync(["-s", serial, "shell", "dumpsys", "package", AppPackage], 20);
        var m = Regex.Match(answer.Output, @"versionName=(\S+)");
        return m.Success ? m.Groups[1].Value : null;
    }

    /// <summary>Installs or updates the app.</summary>
    public async Task InstallAsync(string serial, string apkPath)
    {
        var answer = await RunAsync(["-s", serial, "install", "-r", apkPath], 300);
        var output = answer.Everything;
        if (answer.Code == 0 && output.Contains("Success")) return;
        throw new H_PhoneException(output switch
        {
            _ when output.Contains("INSTALL_FAILED_UPDATE_INCOMPATIBLE") || output.Contains("signatures do not match") =>
                "This phone has a different app with the same name. Remove it on the phone first.",
            _ when output.Contains("INSTALL_FAILED_USER_RESTRICTED") || output.Contains("Install canceled by user") =>
                "The phone refused the install. Unlock its screen and try again.",
            _ when output.Contains("INSTALL_FAILED_INSUFFICIENT_STORAGE") => "The phone is out of space. Free some space and try again.",
            _ when output.Contains("INSTALL_FAILED_OLDER_SDK") => "This phone runs an Android version that is too old (Android 8 or newer is needed).",
            _ when output.Contains("not found") || output.Contains("offline") || output.Contains("closed") =>
                "The phone went away during the install.",
            _ => "The install didn't finish. Unlock the phone, check the cable and try again.",
        });
    }

    /// <summary>Pairs a phone over Wi-Fi with the code from Wireless debugging > Pair device with pairing code.</summary>
    public async Task PairAsync(string address, string code)
    {
        var output = (await RunAsync(["pair", address, code], 30)).Everything;
        if (!output.Contains("Successfully paired"))
            throw new H_PhoneException(output.Contains("Wrong password") || output.Contains("protocol fault")
                ? "The phone didn't accept that code. Open the pairing screen again and type the new code."
                : "The phone didn't answer. Check that it is on the same Wi-Fi and the pairing screen is still open.");
    }

    /// <summary>Connects a paired phone over Wi-Fi (the address on the Wireless debugging screen).</summary>
    public async Task<bool> ConnectAsync(string address) => (await RunAsync(["connect", address], 15)).Everything.Contains("connected to");

    bool serverUp;
    bool serverIsOurs;

    ProcessStartInfo StartInfo(string[] args, bool redirect)
    {
        var psi = new ProcessStartInfo(Adb)
        {
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardOutput = redirect,
            RedirectStandardError = redirect,
            WorkingDirectory = Folder,
        };
        if (redirect)
        {
            psi.StandardOutputEncoding = Encoding.UTF8;
            psi.StandardErrorEncoding = Encoding.UTF8;
        }
        psi.ArgumentList.Add("-P");
        psi.ArgumentList.Add(port.ToString());
        foreach (var a in args) psi.ArgumentList.Add(a);
        psi.Environment["ANDROID_ADB_SERVER_PORT"] = port.ToString();
        return psi;
    }

    static Process Start(ProcessStartInfo info)
    {
        const string blocked = "Windows didn't start Google's Android tools. A virus scanner may be blocking them.";
        try { return Process.Start(info) ?? throw new H_PhoneException(blocked); }
        catch (Win32Exception) { throw new H_PhoneException(blocked); }
    }

    /// <summary>
    /// The adb server stays running after the first call. Started with redirected output it would keep our pipes open and
    /// every read would hang, so it gets its own start without them.
    /// </summary>
    async Task StartServerAsync()
    {
        var wasThere = SomebodyListens();
        using var server = Start(StartInfo(["start-server"], redirect: false));
        using var limit = new CancellationTokenSource(TimeSpan.FromSeconds(30));
        try { await server.WaitForExitAsync(limit.Token); }
        catch (OperationCanceledException) { throw new H_PhoneException("Google's Android tools didn't start."); }
        serverUp = true;
        serverIsOurs |= !wasThere;
    }

    bool SomebodyListens()
    {
        try { return IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpListeners().Any(l => l.Port == port); }
        catch (NetworkInformationException) { return true; }
    }

    /// <summary>
    /// Ends the adb server when this app started it (it runs from the app's folder, which can't be deleted meanwhile), but
    /// not while another program is connected to it.
    /// </summary>
    public void StopServer()
    {
        if (!serverIsOurs || !Ready) return;
        try
        {
            var connections = IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpConnections();
            if (connections.Any(c => c.LocalEndPoint.Port == port && c.State == TcpState.Established)) return;
            using var stop = Start(StartInfo(["kill-server"], redirect: false));
            stop.WaitForExit(3000);
        }
        catch (Exception e) when (e is H_PhoneException or NetworkInformationException) { }
    }

    /// <summary>What one adb call printed. adb's remarks about its server go to Errors, some of its refusals too.</summary>
    sealed record Answer(int Code, string Output, string Errors)
    {
        public string Everything => Output + Errors;
    }

    async Task<Answer> RunAsync(string[] args, int seconds)
    {
        if (!Ready) throw new H_PhoneException("The Android tools aren't downloaded yet.");
        if (!serverUp) await StartServerAsync();

        using var p = Start(StartInfo(args, redirect: true));
        using var limit = new CancellationTokenSource(TimeSpan.FromSeconds(seconds));
        try
        {
            var stdout = p.StandardOutput.ReadToEndAsync();
            var stderr = p.StandardError.ReadToEndAsync();
            await p.WaitForExitAsync(limit.Token);
            // the limit counts for the reads too: a server that call had to start itself holds the pipes open
            return new Answer(p.ExitCode, await stdout.WaitAsync(limit.Token), await stderr.WaitAsync(limit.Token));
        }
        catch (OperationCanceledException)
        {
            serverUp = false; // the next call starts it again, the right way
            try { p.Kill(); }
            catch (Exception e) when (e is InvalidOperationException or Win32Exception) { }
            throw new H_PhoneException("The phone took too long to answer.");
        }
    }
}
