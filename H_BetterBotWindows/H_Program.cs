namespace H_BetterBot;

/// <summary>
/// Command line. Users only ever get --tray (from the Start with Windows entry) and --updated (after an update);
/// --prepare-stick is the app starting itself elevated to erase the chosen USB stick (see H_StickEraser).
/// The rest is for development: --robot pins one address and turns the network search off, --data keeps the
/// settings in another folder, --apk and --robot-files stand in for downloads, --usb-zip for the robot install file the app
/// carries, --usb-stand-in plays the USB stick with a folder (--usb-stand-in-refuse: as if Windows' permission was refused;
/// --usb-stand-in-format FAT32 | NTFS | exFAT | GPT | BIG | none: what the stand-in is formatted as; --usb-stand-in-fail erase |
/// copy | check | gone: the step that fails; --usb-stand-in-eject veto | gone: Windows keeps it, or it vanishes once it's out),
/// --usb-label names the erased stick instead of keeping its name, --usb-no-eject leaves a real stick in, --usb-eject-check
/// &lt;disk number&gt; prints what Eject would let go of and quits, --devtools opens F12, --show-tray-menu (debug builds) opens the
/// tray's menu for a picture.
/// </summary>
public sealed record H_Options(bool Tray, bool Updated, string? Robot, string? DataFolder, string? Apk, string? RobotFiles, bool DevTools,
    string? UsbZip, string? UsbStandIn, bool UsbStandInRefuse, string? UsbLabel, string UsbStandInFormat, string? UsbStandInFail,
    string? UsbStandInEject, bool UsbNoEject)
{
    public static H_Options Parse(string[] args)
    {
        string? Value(string name)
        {
            var i = Array.IndexOf(args, name);
            return i >= 0 && i + 1 < args.Length ? args[i + 1] : null;
        }
        return new H_Options(
            args.Contains("--tray"), args.Contains("--updated"), Value("--robot"), Value("--data"),
            Value("--apk"), Value("--robot-files"), args.Contains("--devtools"),
            Value("--usb-zip"), Value("--usb-stand-in"), args.Contains("--usb-stand-in-refuse"), Value("--usb-label"),
            Value("--usb-stand-in-format") ?? "FAT32", Value("--usb-stand-in-fail"),
            Value("--usb-stand-in-eject"), args.Contains("--usb-no-eject"));
    }
}

static class H_Program
{
    const string InstanceName = @"Local\H_BetterBot";

    [STAThread]
    static void Main(string[] args)
    {
        // the elevated copy only erases the stick and quits: no window, no single-instance lock
        if (args.Length > 0 && args[0] == "--prepare-stick") Environment.Exit(H_StickEraser.PrepareElevated(args));
        // development: names the USB device Eject would let go of for a disk number, and ejects nothing
        if (args.Length > 1 && args[0] == "--usb-eject-check")
        {
            var stick = H_UsbStick.List().FirstOrDefault(s => s.Number.ToString() == args[1]);
            Console.WriteLine(stick == null ? "no stick" : H_UsbStick.EjectTarget(stick)?.Id ?? "none");
            Environment.Exit(0);
        }

        var options = H_Options.Parse(args);
        if (options.DataFolder != null) H_AppSettings.UseFolder(options.DataFolder);

        // One copy per user. A second start (a double-click while it sits in the tray) only brings the first one forward.
        // A --data copy (a portable copy or a test) is its own profile: its own lock and its own saved passwords.
        var profile = options.DataFolder == null ? "" : Convert.ToHexString(
            System.Security.Cryptography.SHA256.HashData(System.Text.Encoding.UTF8.GetBytes(Path.GetFullPath(options.DataFolder).ToLowerInvariant())))[..12];
        H_Credentials.Profile = profile;
        var instance = InstanceName + (profile == "" ? "" : "." + profile);
        using var single = new Mutex(true, instance, out var first);
        using var show = new EventWaitHandle(false, EventResetMode.AutoReset, instance + ".Show");
        if (!first)
        {
            show.Set();
            return;
        }

        ApplicationConfiguration.Initialize();
        // a mistake in one click should not end the app: it is written down and the app goes on
        Application.SetUnhandledExceptionMode(UnhandledExceptionMode.CatchException);
        Application.ThreadException += (_, e) => WriteErrorLog(e.Exception);
        AppDomain.CurrentDomain.UnhandledException += (_, e) => WriteErrorLog(e.ExceptionObject as Exception);
        TaskScheduler.UnobservedTaskException += (_, e) => WriteErrorLog(e.Exception);
        H_Updater.CleanUp();
        // a --data copy leaves the entry of the installed app alone
        if (options.DataFolder == null) H_StartWithWindows.Refresh();
        using (var app = new H_App(options, show))
            Application.Run(app);

        if (H_Updater.RestartArguments is { } restart)
        {
            single.ReleaseMutex();
            System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(Environment.ProcessPath!, restart) { UseShellExecute = false });
        }
    }

    /// <summary>%LOCALAPPDATA%\H_BetterBot\error.log, the last 200 KB; asked for in problem reports.</summary>
    internal static void WriteErrorLog(Exception? e)
    {
        if (e == null) return;
        try
        {
            var path = Path.Combine(H_AppSettings.Folder, "error.log");
            Directory.CreateDirectory(H_AppSettings.Folder);
            if (File.Exists(path) && new FileInfo(path).Length > 200_000) File.Delete(path);
            File.AppendAllText(path, $"{DateTimeOffset.Now:yyyy-MM-dd HH:mm:ss} H Better Bot {H_Updater.Installed}{Environment.NewLine}{e}{Environment.NewLine}{Environment.NewLine}");
        }
        catch (IOException) { }
        catch (UnauthorizedAccessException) { }
    }
}
