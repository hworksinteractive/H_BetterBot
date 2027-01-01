using System.IO.Compression;
using System.Reflection;
using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace H_BetterBot;

/// <summary>A newer release on the project's GitHub page.</summary>
public sealed record H_Release(string Version, string Notes, string PageUrl, IReadOnlyDictionary<string, string> Assets);

/// <summary>
/// Updates from the project's GitHub releases. Every download is checked against SHA256SUMS, and SHA256SUMS itself
/// must carry the project's signature (SHA256SUMS.sig, ECDSA P-256): a changed release file is refused.
/// </summary>
public static class H_Updater
{
    public static string Installed { get; } =
        Assembly.GetExecutingAssembly().GetName().Version is { } v ? $"{v.Major}.{v.Minor}.{v.Build}" : "0.0.0";

    public static string Repo { get; } =
        Assembly.GetExecutingAssembly().GetCustomAttributes<AssemblyMetadataAttribute>()
            .FirstOrDefault(a => a.Key == "UpdateRepo")?.Value ?? "";

    public static bool Enabled => Repo.Length > 0;

    static readonly HttpClient Http = CreateClient();

    // for the small answers; the release's files come through H_Download
    static HttpClient CreateClient()
    {
        var http = new HttpClient { Timeout = TimeSpan.FromSeconds(30) };
        http.DefaultRequestHeaders.UserAgent.ParseAdd($"H_BetterBot/{Installed}");
        http.DefaultRequestHeaders.Accept.ParseAdd("application/vnd.github+json");
        return http;
    }

    sealed class GitHubRelease
    {
        [JsonPropertyName("tag_name")] public string Tag { get; set; } = "";
        [JsonPropertyName("body")] public string? Body { get; set; }
        [JsonPropertyName("html_url")] public string Page { get; set; } = "";
        [JsonPropertyName("draft")] public bool Draft { get; set; }
        [JsonPropertyName("prerelease")] public bool Prerelease { get; set; }
        [JsonPropertyName("assets")] public List<GitHubAsset> Assets { get; set; } = [];
    }

    sealed class GitHubAsset
    {
        [JsonPropertyName("name")] public string Name { get; set; } = "";
        [JsonPropertyName("browser_download_url")] public string Url { get; set; } = "";
    }

    /// <summary>The project's latest published release (the phone and robot files come from it too), or null.</summary>
    public static async Task<H_Release?> LatestAsync()
    {
        if (!Enabled) return null;
        var json = await Http.GetStringAsync($"https://api.github.com/repos/{Repo}/releases/latest");
        var r = JsonSerializer.Deserialize<GitHubRelease>(json);
        if (r is null || r.Draft || r.Prerelease) return null;
        var version = r.Tag.TrimStart('v');
        return new H_Release(version, r.Body?.Trim() ?? "", r.Page, r.Assets.ToDictionary(a => a.Name, a => a.Url));
    }

    public static string WindowsAsset(string version) => $"H_BetterBot-{version}-win-x64.zip";
    public static string PhoneAsset(string version) => $"H_BetterBot-{version}.apk";
    public static string RobotAsset(string version) => $"H_BetterBotRobot-{version}-linux-arm64";
    public static string RobotWebAsset(string version) => $"H_BetterBotRobot-{version}-web.tar.gz";

    /// <summary>Set once the new version is in place; Main starts it after this copy has let go of its single-instance lock.</summary>
    public static string? RestartArguments { get; private set; }

    /// <summary>A release's SHA256SUMS byte for byte as published, its signature, and the checksums read from it.</summary>
    public sealed record SignedSums(byte[] Text, byte[] Signature, Dictionary<string, string> Map);

    /// <summary>The release's checksums, after their signature was verified. Throws when it doesn't verify.</summary>
    public static async Task<Dictionary<string, string>> VerifiedSumsAsync(H_Release release) => (await SignedSumsAsync(release)).Map;

    /// <summary>
    /// The release's checksums after their signature was verified, with the signed bytes kept as they came: the robot
    /// checks the same signature before it installs its files. Throws when it doesn't verify.
    /// </summary>
    public static async Task<SignedSums> SignedSumsAsync(H_Release release)
    {
        if (!release.Assets.TryGetValue("SHA256SUMS", out var sumsUrl) || !release.Assets.TryGetValue("SHA256SUMS.sig", out var sigUrl))
            throw new InvalidDataException("This release has no signed checksums, so it isn't installed.");
        var sums = await Http.GetByteArrayAsync(sumsUrl);
        var sig = await Http.GetByteArrayAsync(sigUrl);
        if (!SignatureOk(sums, sig))
            throw new InvalidDataException("This release's signature doesn't match H Better Bot's key, so it isn't installed.");
        return new SignedSums(sums, sig, ParseSums(Encoding.UTF8.GetString(sums)));
    }

    static string Downloads => Path.Combine(H_AppSettings.Folder, "downloads");

    /// <summary>
    /// The path of one release file that fits the verified checksums: the one an earlier try downloaded, else a new
    /// download. Throws HttpRequestException when that stopped, InvalidDataException when the file isn't the right one.
    /// </summary>
    public static async Task<string> DownloadAsync(H_Release release, string name, Dictionary<string, string> sums, IProgress<double>? progress = null)
    {
        if (!release.Assets.TryGetValue(name, out var url)) throw new InvalidDataException($"The release has no {name}.");
        if (!sums.TryGetValue(name, out var expected)) throw new InvalidDataException($"The release has no checksum for {name}.");
        var path = Path.Combine(Downloads, name);
        await H_Download.FileAsync(url, path, expected, progress);
        return path;
    }

    /// <summary>
    /// Puts the new version in this app's place. Windows lets a running program be renamed but not overwritten, so this
    /// one becomes H_BetterBot.old.exe (deleted on the next start) and the new exe is copied in under the real name.
    /// The caller then quits; Main starts the new copy.
    /// </summary>
    public static void InstallAndRestart(string zipPath, string extraArguments = "")
    {
        var exe = Environment.ProcessPath ?? throw new InvalidOperationException("No path for this app");
        var dir = Path.GetDirectoryName(exe)!;
        var staging = Path.Combine(H_AppSettings.Folder, "update");
        if (Directory.Exists(staging)) Directory.Delete(staging, recursive: true);
        ZipFile.ExtractToDirectory(zipPath, staging);
        var fresh = Directory.GetFiles(staging, "H_BetterBot.exe", SearchOption.AllDirectories).FirstOrDefault()
            ?? throw new InvalidDataException("The update has no H_BetterBot.exe.");
        var old = Path.Combine(dir, "H_BetterBot.old.exe");
        if (File.Exists(old)) File.Delete(old);
        File.Move(exe, old);
        try
        {
            File.Copy(fresh, exe);
        }
        catch
        {
            File.Move(old, exe);
            throw;
        }
        RestartArguments = ("--updated " + extraArguments).Trim();
    }

    /// <summary>Leftovers of the last run: the exe an update replaced, unpacked files, downloads.</summary>
    public static void CleanUp()
    {
        static void Remove(string path)
        {
            try
            {
                if (Directory.Exists(path)) Directory.Delete(path, recursive: true);
                else File.Delete(path);
            }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
        }
        Remove(Path.Combine(Path.GetDirectoryName(Environment.ProcessPath!)!, "H_BetterBot.old.exe"));
        Remove(Path.Combine(H_AppSettings.Folder, "update"));
        Remove(Downloads);
    }

    public static bool SignatureOk(byte[] data, byte[] derSignature)
    {
        using var key = ECDsa.Create();
        using var pem = Assembly.GetExecutingAssembly().GetManifestResourceStream("H_ReleaseSigning.pub.pem")
            ?? throw new InvalidOperationException("The release key is missing from this build.");
        key.ImportFromPem(new StreamReader(pem).ReadToEnd());
        return key.VerifyData(data, derSignature, HashAlgorithmName.SHA256, DSASignatureFormat.Rfc3279DerSequence);
    }

    /// <summary>"1.10.0" > "1.9.2"; anything after "-" is ignored.</summary>
    public static bool IsNewer(string candidate, string installed)
    {
        static int[] Parts(string v) => v.Trim().TrimStart('v').Split('-')[0].Split('.')
            .Select(p => int.TryParse(p, out var n) ? n : 0).ToArray();
        var a = Parts(candidate);
        var b = Parts(installed);
        for (var i = 0; i < Math.Max(a.Length, b.Length); i++)
        {
            var x = i < a.Length ? a[i] : 0;
            var y = i < b.Length ? b[i] : 0;
            if (x != y) return x > y;
        }
        return false;
    }

    public static Dictionary<string, string> ParseSums(string text)
    {
        var sums = new Dictionary<string, string>(StringComparer.Ordinal);
        foreach (var line in text.Split('\n'))
        {
            var parts = line.Trim().Split((char[]?)null, 2, StringSplitOptions.RemoveEmptyEntries);
            if (parts.Length == 2 && parts[0].Length == 64 && parts[0].All(Uri.IsHexDigit))
                sums[parts[1].TrimStart('*')] = parts[0].ToLowerInvariant();
        }
        return sums;
    }
}
