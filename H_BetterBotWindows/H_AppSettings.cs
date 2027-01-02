using System.Text.Json;
using Microsoft.Win32;

namespace H_BetterBot;

/// <summary>What the app remembers between runs, in %LOCALAPPDATA%\H_BetterBot\settings.json.</summary>
public sealed class H_AppSettings
{
    /// <summary>The robot's home address; its password and the relay key live in Windows' Credential Manager.</summary>
    public string? RobotAddress { get; set; }
    public string? RobotName { get; set; }
    /// <summary>
    /// The id of the robot this PC signed in to (public, the robot's status shows it). A different robot at the home
    /// address gets neither the password nor the sign-in. Null = not signed in yet, or the robot couldn't save an id.
    /// </summary>
    public string? RobotId { get; set; }
    /// <summary>The relay a connect link brought; empty = home only.</summary>
    public string? RelayAddress { get; set; }
    public bool CheckForUpdates { get; set; } = true;
    public DateTimeOffset LastUpdateCheck { get; set; }
    public string? SkippedVersion { get; set; }
    /// <summary>The last version the tray announced, so each one is announced once.</summary>
    public string? AnnouncedVersion { get; set; }
    /// <summary>The same for the robot's software: each robot update is announced once.</summary>
    public string? AnnouncedRobotVersion { get; set; }
    /// <summary>The notes of the update being installed, shown once by the new version.</summary>
    public string? UpdateNotes { get; set; }
    public bool ToldAboutTray { get; set; }
    public int[]? WindowBounds { get; set; }
    public bool WindowMaximized { get; set; }
    /// <summary>Wi-Fi phones paired once ("192.168.1.30:37099"), connected again when the Phones page opens.</summary>
    public List<string> WifiPhones { get; set; } = [];
    /// <summary>Phones the user chose Forget for (their own serial numbers): left out of the list until shown again.</summary>
    public List<string> HiddenPhones { get; set; } = [];
    /// <summary>The Wi-Fi addresses of forgotten phones, connected again when those phones are shown again.</summary>
    public List<string> ForgottenAddresses { get; set; } = [];
    /// <summary>Where the robot camera's pictures go; null = Pictures\H Better Bot.</summary>
    public string? PicturesFolder { get; set; }
    /// <summary>Where the robot camera's videos go; null = Videos\H Better Bot.</summary>
    public string? VideosFolder { get; set; }
    /// <summary>The microphone for Talk, by Windows' id for it; null = the one Windows uses for calls.</summary>
    public string? Microphone { get; set; }
    /// <summary>adb's server port; 5037 is adb's own default.</summary>
    public int AdbPort { get; set; } = 5037;

    public static string Folder { get; private set; } =
        Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "H_BetterBot");

    /// <summary>Development only (--data): settings, downloads and the browser profile in another folder.</summary>
    public static void UseFolder(string folder) => Folder = Path.GetFullPath(folder);

    static string FilePath => Path.Combine(Folder, "settings.json");
    static readonly JsonSerializerOptions Json = new() { WriteIndented = true };

    public static H_AppSettings Load()
    {
        try
        {
            if (File.Exists(FilePath))
                return JsonSerializer.Deserialize<H_AppSettings>(File.ReadAllText(FilePath)) ?? new H_AppSettings();
        }
        catch (Exception e) when (e is IOException or JsonException or UnauthorizedAccessException)
        {
            // a broken file only costs the remembered values
        }
        return new H_AppSettings();
    }

    public void Save()
    {
        try
        {
            Directory.CreateDirectory(Folder);
            var tmp = FilePath + ".tmp";
            File.WriteAllText(tmp, JsonSerializer.Serialize(this, Json));
            File.Move(tmp, FilePath, overwrite: true);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // a virus scanner holds the file for a moment; the next save writes everything again
        }
    }
}

/// <summary>The per-user "start with Windows" entry. Off until the user turns it on.</summary>
public static class H_StartWithWindows
{
    const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
    const string Name = "H Better Bot";

    static string Command => $"\"{Environment.ProcessPath}\" --tray";

    public static bool IsOn
    {
        get
        {
            using var key = Registry.CurrentUser.OpenSubKey(RunKey);
            return key?.GetValue(Name) is string;
        }
    }

    public static void Set(bool on)
    {
        using var key = Registry.CurrentUser.CreateSubKey(RunKey);
        if (on) key.SetValue(Name, Command);
        else key.DeleteValue(Name, throwOnMissingValue: false);
    }

    /// <summary>The app moved (a new version unzipped elsewhere): point the entry at this copy.</summary>
    public static void Refresh()
    {
        if (!IsOn) return;
        using var key = Registry.CurrentUser.CreateSubKey(RunKey);
        if (key.GetValue(Name) as string != Command) key.SetValue(Name, Command);
    }
}
