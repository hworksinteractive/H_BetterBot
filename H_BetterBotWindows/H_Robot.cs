using System.Net;
using System.Net.Http.Headers;
using System.Net.NetworkInformation;
using System.Net.Http.Json;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Web;

namespace H_BetterBot;

/// <summary>Robot addresses: typed text to a base URL, and which hosts count as the home network.</summary>
public static class H_Endpoint
{
    public const int DefaultPort = 8080;

    /// <summary>"192.168.1.20", "192.168.1.20:8080" or a full URL to the robot's base URL. Throws FormatException with a plain message.</summary>
    public static Uri Parse(string input, bool keepPath = false)
    {
        var text = input.Trim().TrimEnd('/');
        if (text.Length == 0) throw new FormatException("Enter the robot's address.");
        if (!text.Contains("://"))
        {
            text = "http://" + text;
            if (!text["http://".Length..].Contains(':')) text += ":" + DefaultPort;
        }
        if (!Uri.TryCreate(text, UriKind.Absolute, out var url) || (url.Scheme != "http" && url.Scheme != "https"))
            throw new FormatException("That is not a valid address.");
        if (url.Scheme == "http" && !IsPrivateHost(url.Host))
            throw new FormatException("Plain http:// is allowed only for an address at home. Use https:// for anything on the internet.");
        var path = keepPath ? url.AbsolutePath.TrimEnd('/') + "/" : "/";
        return new UriBuilder(url.Scheme, url.Host, url.Port, path).Uri;
    }

    public static bool IsPrivateHost(string host)
    {
        var h = host.ToLowerInvariant().Trim('[', ']');
        if (h == "localhost" || h.EndsWith(".local") || h.EndsWith(".lan") || h.EndsWith(".home.arpa")) return true;
        if (IPAddress.TryParse(h, out var ip))
        {
            if (IPAddress.IsLoopback(ip)) return true;
            var b = ip.GetAddressBytes();
            if (b.Length == 4)
                return b[0] == 10 || (b[0] == 172 && b[1] >= 16 && b[1] <= 31) || (b[0] == 192 && b[1] == 168) ||
                       (b[0] == 169 && b[1] == 254) || (b[0] == 100 && b[1] >= 64 && b[1] <= 127); // the last: VPNs like Tailscale
            return ip.IsIPv6LinkLocal || ip.IsIPv6UniqueLocal;
        }
        return false;
    }

    /// <summary>"http://192.168.1.20:8080" without the trailing slash, for showing and for comparing origins.</summary>
    public static string Origin(Uri u) => u.GetLeftPart(UriPartial.Authority);
}

/// <summary>The user's relay: the robot's API under Base, opened with Key.</summary>
public sealed record H_Relay(Uri Base, string Key)
{
    public override string ToString() => $"H_Relay({Base})"; // never the key
}

/// <summary>
/// What a robot's connect code carries: hbetterbot://connect?v=1&amp;name=..&amp;home=..&amp;remote=..&amp;key=..
/// Never the password. The same rules as the phone app's parser.
/// </summary>
public sealed record H_ConnectLink(string Name, Uri Home, H_Relay? Relay)
{
    const string Prefix = "hbetterbot://connect";

    public const string NotOurs = "That is not an H Better Bot link.";
    public const string Incomplete = "This link is incomplete. Copy it again from System > Connect a phone or computer on the robot's page.";
    public const string Newer = "This link is from a newer H Better Bot. Update this app, then try again.";
    public const string NotHome = "This link points to an address on the internet, not to a robot at home, so the app won't use it.";
    public const string RelayNotSecure = "The relay address in this link is not secure, so the app won't use it.";

    public static bool LooksLikeOurs(string text) => text.Trim().StartsWith(Prefix, StringComparison.OrdinalIgnoreCase);

    /// <summary>Throws FormatException with one of the messages above.</summary>
    public static H_ConnectLink Parse(string text, bool testRelay = false)
    {
        var t = text.Trim();
        if (!LooksLikeOurs(t)) throw new FormatException(NotOurs);
        var queryAt = t.IndexOf('?');
        if (queryAt < 0) throw new FormatException(Incomplete);
        var q = HttpUtility.ParseQueryString(t[(queryAt + 1)..]);
        switch (q["v"])
        {
            case "1": break;
            case null: throw new FormatException(Incomplete);
            default: throw new FormatException(Newer);
        }

        var homeText = q["home"];
        if (string.IsNullOrWhiteSpace(homeText)) throw new FormatException(Incomplete);
        Uri home;
        try { home = H_Endpoint.Parse(homeText); }
        catch (FormatException) { throw new FormatException(NotHome); }
        if (!H_Endpoint.IsPrivateHost(home.Host)) throw new FormatException(NotHome);

        var remote = string.IsNullOrWhiteSpace(q["remote"]) ? null : q["remote"];
        var key = string.IsNullOrWhiteSpace(q["key"]) ? null : q["key"];
        if ((remote == null) != (key == null)) throw new FormatException(Incomplete);

        H_Relay? relay = null;
        if (remote != null && key != null)
        {
            Uri relayBase;
            try { relayBase = H_Endpoint.Parse(remote, keepPath: true); }
            catch (FormatException) { throw new FormatException(RelayNotSecure); }
            if (relayBase.Scheme != "https" && !(testRelay && H_Endpoint.IsPrivateHost(relayBase.Host)))
                throw new FormatException(RelayNotSecure);
            if (key.Length < 32 || key.Length > 128 || !key.All(Uri.IsHexDigit)) throw new FormatException(Incomplete);
            relay = new H_Relay(relayBase, key.ToLowerInvariant());
        }
        var name = (q["name"] ?? "").Trim();
        return new H_ConnectLink(name.Length > 40 ? name[..40] : name, home, relay);
    }
}

/// <summary>GET /api/robot: public, so robots can be recognized before anyone signs in.</summary>
public sealed class H_RobotStatus
{
    const string OurProduct = "H Better Bot";

    [JsonPropertyName("product")] public string Product { get; set; } = "";
    [JsonPropertyName("version")] public string Version { get; set; } = "";
    [JsonPropertyName("needsPassword")] public bool NeedsPassword { get; set; }
    /// <summary>False while the robot's own controller is still starting; commands answer 503 until then.</summary>
    [JsonPropertyName("ready")] public bool Ready { get; set; }
    /// <summary>The robot's own random id; null when it couldn't save one.</summary>
    [JsonPropertyName("robotId")] public string? RobotId { get; set; }

    /// <summary>
    /// Asks [root] what answers there. Status is null when it isn't a robot running H Better Bot, Code is null when nothing
    /// answered within [wait].
    /// </summary>
    public static async Task<(H_RobotStatus? Status, HttpStatusCode? Code)> ReadAsync(HttpClient http, Uri root, TimeSpan wait,
        string? relayKey = null, CancellationToken ct = default)
    {
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
        cts.CancelAfter(wait);
        try
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, new Uri(root, "api/robot"));
            if (relayKey != null) req.Headers.Add("X-Relay-Key", relayKey);
            using var resp = await http.SendAsync(req, cts.Token);
            if (!resp.IsSuccessStatusCode) return (null, resp.StatusCode);
            try
            {
                var s = await resp.Content.ReadFromJsonAsync<H_RobotStatus>(cts.Token);
                return (s?.Product == OurProduct ? s : null, resp.StatusCode);
            }
            catch (Exception e) when (e is JsonException or NotSupportedException or InvalidOperationException)
            {
                return (null, resp.StatusCode); // it answered, but not with a robot status
            }
        }
        catch (Exception e) when (e is HttpRequestException or IOException or OperationCanceledException)
        {
            return (null, null);
        }
    }
}

/// <summary>One problem in the robot's plain words.</summary>
public sealed class H_RobotProblem
{
    [JsonPropertyName("says")] public string Says { get; set; } = "";
}

/// <summary>GET /api/status, the fields the tray and the bar show.</summary>
public sealed class H_RobotState
{
    [JsonPropertyName("state")] public string State { get; set; } = "";
    [JsonPropertyName("battery")] public int Battery { get; set; }
    [JsonPropertyName("errorCode")] public int ErrorCode { get; set; }
    [JsonPropertyName("charging")] public bool Charging { get; set; }
    [JsonPropertyName("docked")] public bool Docked { get; set; }
    /// <summary>What the robot itself reports as wrong; a robot from before this field sends none.</summary>
    [JsonPropertyName("problems")] public List<H_RobotProblem>? Problems { get; set; }

    /// <summary>Something is wrong and the robot stands still away from its dock. On the dock or on its way a problem can wait.</summary>
    bool NeedsAHand => Problems is { Count: > 0 } && !Docked && State is not ("cleaning" or "returning");

    /// <summary>The same words as the phone app; a robot that needs a hand says why instead: one line is all there is room for.</summary>
    public string Words => NeedsAHand ? Problems![0].Says : State switch
    {
        "cleaning" => "Cleaning",
        "returning" => "Returning to dock",
        "paused" => "Paused",
        "error" => "Needs attention",
        "docked" => Charging ? "Charging" : "Docked",
        "idle" => "Idle",
        _ => State.Length > 0 ? char.ToUpperInvariant(State[0]) + State[1..] : "Idle",
    };

    public bool NeedsAttention => State == "error" || ErrorCode != 0 || NeedsAHand;
}

// NotOurs: something answers at the robot's address, but not as H Better Bot (another program on its page port)
public enum H_Route { Home, Relay, NoAnswer, RelayRefused, RelayNoRobot, OtherRobot, NotOurs }

public enum H_SignIn { Ok, WrongPassword, Wait, NoPassword, NoAnswer, OtherRobot }

/// <summary>Thrown for a failed robot call; Message is already in plain words. Status is null when nothing answered.</summary>
public sealed class H_RobotException(string message, HttpStatusCode? status = null) : Exception(message)
{
    public HttpStatusCode? Status { get; } = status;
}

/// <summary>
/// One robot, reached at home first and through the user's relay only when its connect link brought one.
/// Signs in once with the password and keeps the token; a 401 gets one quiet sign-in again, a 429 is waited out.
/// </summary>
public sealed class H_RobotClient(Uri home, H_Relay? relay)
{
    public const string RelayRefused = "Your relay doesn't accept this PC anymore. Copy a fresh connect link from the robot's System page at home.";
    public const string RelayNoRobot = "The robot isn't connected to your relay right now. It reconnects by itself while it's on and online.";
    public const string OtherRobotText = "A different robot answers at the home address.";
    /// <summary>The words under the page's "A different robot answers here".</summary>
    public const string OtherRobotHelp = "It isn't the robot this PC knows, so nothing was sent to it, not even the password. On your own network your robot opens again by itself. " +
        "Reset or replaced your robot? Sign in to it again.";
    const string NoAnswerText = "The robot didn't answer.";
    const string UnreachableText = "Couldn't reach the robot. Check that it is on, then try again.";

    static readonly TimeSpan HomeWait = TimeSpan.FromSeconds(2.5);
    static readonly TimeSpan RelayWait = TimeSpan.FromSeconds(8);

    /// <summary>The id of the robot this PC signed in to; null = none known, then nothing is compared.</summary>
    public string? PinnedId { get; set; }

    /// <summary>Called with the robot's id once the robot accepted the password or a token, so the app can keep it.</summary>
    public Action<string?>? Pinned { get; set; }

    // Windows says when an address changes (another network): the next request with a secret looks at the robot again.
    static int networkEpoch;
    static H_RobotClient() => NetworkChange.NetworkAddressChanged += (_, _) => Interlocked.Increment(ref networkEpoch);
    int checkedEpoch = -1;
    DateTimeOffset checkedAt;
    int routeEpoch = -1;
    DateTimeOffset routeAt;

    public Uri Home { get; } = home;
    public H_Relay? Relay { get; } = relay;
    public Uri? Base { get; private set; }
    public bool ViaRelay => Relay != null && Base == Relay.Base;
    public string? Token { get; private set; }
    public H_RobotStatus? Status { get; private set; }

    /// <summary>After too many wrong passwords the robot takes none before this.</summary>
    public DateTimeOffset WaitUntil { get; private set; }
    public int WaitSeconds => Math.Max(0, (int)Math.Ceiling((WaitUntil - DateTimeOffset.Now).TotalSeconds));

    string? password;

    static readonly HttpClient Http = new(new SocketsHttpHandler
    {
        ConnectTimeout = TimeSpan.FromSeconds(3),
        UseCookies = false,
        AllowAutoRedirect = false,
    })
    {
        Timeout = System.Threading.Timeout.InfiniteTimeSpan,
        DefaultRequestHeaders = { { "User-Agent", $"H_BetterBot/{H_Updater.Installed}" } },
    };

    static readonly JsonSerializerOptions Json = new(JsonSerializerDefaults.Web);

    /// <summary>The same robot without its session. An answer still on its way to the old client signs nobody in here.</summary>
    public H_RobotClient SignedOut() => new(Home, Relay) { Base = Base, Status = Status, PinnedId = PinnedId, Pinned = Pinned };

    /// <summary>On the relay, and home may answer again: the PC changed its network, or a few minutes went by.</summary>
    public bool MayBeHomeAgain =>
        ViaRelay && (routeEpoch != Volatile.Read(ref networkEpoch) || DateTimeOffset.Now - routeAt > TimeSpan.FromMinutes(3));

    /// <summary>Home first (a short wait), then the relay. Sets Base and Status when one answers.</summary>
    public async Task<H_Route> FindRouteAsync(CancellationToken ct = default)
    {
        routeEpoch = Volatile.Read(ref networkEpoch);
        routeAt = DateTimeOffset.Now;
        var atHome = await H_RobotStatus.ReadAsync(Http, Home, HomeWait, ct: ct);
        // with an id pinned only this PC's robot counts as home; a stranger's robot there gets nothing
        var otherAtHome = atHome.Status is { } st && PinnedId != null && st.RobotId != PinnedId;
        if (atHome.Status is { } s && !otherAtHome)
        {
            Base = Home;
            Status = s;
            checkedEpoch = routeEpoch;
            checkedAt = DateTimeOffset.Now;
            return H_Route.Home;
        }
        var silent = atHome.Code == null ? H_Route.NoAnswer : H_Route.NotOurs;
        if (Relay == null) return otherAtHome ? H_Route.OtherRobot : silent;
        var viaRelay = await H_RobotStatus.ReadAsync(Http, Relay.Base, RelayWait, Relay.Key, ct);
        if (viaRelay.Status is { } r)
        {
            Base = Relay.Base;
            Status = r;
            return H_Route.Relay;
        }
        if (otherAtHome) return H_Route.OtherRobot;
        return viaRelay.Code switch
        {
            HttpStatusCode.NotFound => H_Route.RelayRefused, // the relay answers an unknown key with an empty 404
            HttpStatusCode.BadGateway or HttpStatusCode.ServiceUnavailable => H_Route.RelayNoRobot,
            _ => silent,
        };
    }

    /// <summary>Signs in with [pass]. After Wait, <see cref="WaitUntil"/> says how long.</summary>
    public async Task<H_SignIn> SignInAsync(string pass, CancellationToken ct = default)
    {
        if (Base == null && await FindRouteAsync(ct) is not (H_Route.Home or H_Route.Relay)) return H_SignIn.NoAnswer;
        if (Status!.NeedsPassword) return H_SignIn.NoPassword;
        if (WaitSeconds > 0) return H_SignIn.Wait;
        try
        {
            await RequireOurRobotAsync(fresh: true, ct);
        }
        catch (H_RobotException e)
        {
            return e.Message == OtherRobotText ? H_SignIn.OtherRobot : H_SignIn.NoAnswer;
        }
        try
        {
            using var req = Request(HttpMethod.Post, "api/session/start", new { password = pass }, withToken: false);
            using var cts = Deadline(ct, 10);
            using var resp = await Http.SendAsync(req, cts.Token);
            if (resp.StatusCode == HttpStatusCode.TooManyRequests)
            {
                WaitUntil = DateTimeOffset.Now + (resp.Headers.RetryAfter?.Delta ?? TimeSpan.FromMinutes(1));
                return H_SignIn.Wait;
            }
            if (resp.StatusCode == HttpStatusCode.Unauthorized)
            {
                if (password == pass) password = null; // changed on the robot meanwhile
                return H_SignIn.WrongPassword;
            }
            return resp.IsSuccessStatusCode && await TakeSessionAsync(resp, pass, cts.Token) ? H_SignIn.Ok : H_SignIn.NoAnswer;
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException or JsonException)
        {
            return H_SignIn.NoAnswer;
        }
    }

    /// <summary>
    /// The first password, on a robot that has none yet (right after the USB install); signs in with it.
    /// Returns null when it worked, else a sentence for the page; [Taken]: somebody else set one before.
    /// </summary>
    public async Task<(string? Problem, bool Taken)> SetupPasswordAsync(string pass, CancellationToken ct = default)
    {
        try
        {
            using var req = Request(HttpMethod.Post, "api/home/password/first", new { password = pass }, withToken: false);
            using var cts = Deadline(ct, 10);
            using var resp = await Http.SendAsync(req, cts.Token);
            if (resp.StatusCode == HttpStatusCode.BadRequest)
            {
                var said = await SentenceAsync(resp, plainText: false, cts.Token);
                if (said?.Contains("already configured") != true) return (said ?? "The robot didn't take that password.", false);
                if (Status != null) Status.NeedsPassword = false;
                return ("The robot has a password already. Sign in with it instead.", true);
            }
            return resp.IsSuccessStatusCode && await TakeSessionAsync(resp, pass, cts.Token) ? (null, false) : (UnreachableText, false);
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException or JsonException)
        {
            return (UnreachableText, false);
        }
    }

    /// <summary>The session in the robot's answer to a password; false when there is none in it.</summary>
    async Task<bool> TakeSessionAsync(HttpResponseMessage resp, string pass, CancellationToken ct)
    {
        var body = await resp.Content.ReadFromJsonAsync<TokenBody>(Json, ct);
        if (string.IsNullOrEmpty(body?.Token)) return false;
        Token = body.Token;
        password = pass;
        Accepted();
        return true;
    }

    /// <summary>A token the robot's page got by itself (the user signed in there); kept only when the robot accepts it.</summary>
    public async Task<bool> AdoptTokenAsync(string token, CancellationToken ct = default)
    {
        var before = Token;
        Token = token;
        try
        {
            await SendAsync(HttpMethod.Get, "api/session", null, 5, retrySignIn: false, ct);
            Accepted();
            return true;
        }
        catch (H_RobotException)
        {
            Token = before;
            return false;
        }
    }

    /// <summary>
    /// A token the robot no longer takes means it restarted, maybe on another version (updated from the phone): read
    /// what it runs now. Only the same robot's answer replaces the status; nothing secret goes out with this read.
    /// </summary>
    async Task RereadStatusAsync(CancellationToken ct)
    {
        if (Base == null) return;
        var (s, _) = await H_RobotStatus.ReadAsync(Http, Base, ViaRelay ? RelayWait : HomeWait, ViaRelay ? Relay!.Key : null, ct);
        if (s != null && s.RobotId == Status?.RobotId) Status = s;
    }

    // The robot just accepted the password or a token: the id read when the route was found (before the secret went
    // out) is this PC's robot. Through the relay that may be a new id (reset robot): the relay reaches it by its key.
    void Accepted()
    {
        if (Status == null) return;
        Status.NeedsPassword = false;
        if (Status.RobotId == PinnedId) return;
        PinnedId = Status.RobotId;
        Pinned?.Invoke(PinnedId);
    }

    /// <summary>
    /// Before the token or the password goes to the home address: with an id pinned, the robot there must show it. One
    /// look counts for 5 minutes on the same network; a sign-in ([fresh]) always looks again. No answer sends nothing.
    /// </summary>
    async Task RequireOurRobotAsync(bool fresh, CancellationToken ct)
    {
        if (PinnedId == null || Base != Home) return;
        var epoch = Volatile.Read(ref networkEpoch);
        if (!fresh && checkedEpoch == epoch && DateTimeOffset.Now - checkedAt < TimeSpan.FromMinutes(5)) return;
        var (s, code) = await H_RobotStatus.ReadAsync(Http, Home, HomeWait, ct: ct);
        if (code is not { } c || (int)c is < 200 or > 299) throw new H_RobotException(NoAnswerText);
        if (s?.RobotId != PinnedId)
        {
            checkedEpoch = -1;
            throw new H_RobotException(OtherRobotText);
        }
        checkedEpoch = epoch;
        checkedAt = DateTimeOffset.Now;
    }

    public async Task<H_RobotState> StateAsync(CancellationToken ct = default)
    {
        var text = await SendAsync(HttpMethod.Get, "api/status", null, 8, ct: ct);
        try { return JsonSerializer.Deserialize<H_RobotState>(text, Json) ?? throw new JsonException("empty"); }
        catch (JsonException) { throw new H_RobotException("The robot sent an answer this app doesn't understand.", HttpStatusCode.OK); }
    }

    public Task StartCleaningAsync() => SendAsync(HttpMethod.Post, "api/cleaning/rooms", new { }, 15);

    public Task DockAsync() => SendAsync(HttpMethod.Post, "api/robot/dock", new { }, 15);

    /// <summary>Tells the robot to fetch and install the newest release itself. It answers at once.</summary>
    public Task FetchUpdateAsync() => SendAsync(HttpMethod.Post, "api/software/install", new { }, 20);

    /// <summary>The robot's own update: idle, applying or error, and why the last one failed.</summary>
    public async Task<(string State, string? Error)> SoftwareAsync()
    {
        var text = await SendAsync(HttpMethod.Get, "api/software", null, 10);
        try
        {
            var body = JsonSerializer.Deserialize<SoftwareBody>(text, Json);
            return (body?.State ?? "", string.IsNullOrWhiteSpace(body?.Error) ? null : body.Error);
        }
        catch (JsonException)
        {
            throw new H_RobotException("The robot sent an answer this app doesn't understand.", HttpStatusCode.OK);
        }
    }

    /// <summary>The robot's open status on the way it was last reached; null when it doesn't answer. Nothing secret goes out.</summary>
    public async Task<H_RobotStatus?> LookAsync() => Base == null ? null
        : (await H_RobotStatus.ReadAsync(Http, Base, ViaRelay ? RelayWait : HomeWait, ViaRelay ? Relay!.Key : null)).Status;

    /// <summary>
    /// Sends a build to the robot's manual upload. [sums] + [sig] are the release's SHA256SUMS and its signature, byte
    /// for byte: the robot installs only what they cover.
    /// </summary>
    public async Task UploadBuildAsync(string binaryPath, string? webPath, byte[]? sums, byte[]? sig, CancellationToken ct = default)
    {
        using var form = new MultipartFormDataContent();
        // quoted names: the robot's Go parser takes either, other servers only the quoted form
        form.Add(new StreamContent(File.OpenRead(binaryPath)), "\"binary\"", "\"binary\"");
        if (webPath != null) form.Add(new StreamContent(File.OpenRead(webPath)), "\"web\"", "\"web.tar.gz\"");
        if (sums != null && sig != null)
        {
            form.Add(new ByteArrayContent(sums), "\"sums\"", "\"SHA256SUMS\"");
            form.Add(new ByteArrayContent(sig), "\"sig\"", "\"SHA256SUMS.sig\"");
        }
        await RequireOurRobotAsync(fresh: false, ct);
        using var req = Request(HttpMethod.Post, "api/home/software/upload", null, withToken: true);
        req.Content = form;
        using var cts = Deadline(ct, 600); // as long as the robot itself waits for them
        try
        {
            using var resp = await Http.SendAsync(req, cts.Token);
            if (resp.IsSuccessStatusCode) return;
            var said = await SentenceAsync(resp, plainText: true, cts.Token);
            // 409 is the robot saying what to do first (put it on its dock, stop driving), 403 why it won't install
            // these files (not signed, older than its own): its sentence as it is
            throw new H_RobotException(said == null ? "The robot refused the files."
                : resp.StatusCode is HttpStatusCode.Conflict or HttpStatusCode.Forbidden ? said : $"The robot refused the files: {said}", resp.StatusCode);
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException)
        {
            throw new H_RobotException("The robot went away while the files were sent.");
        }
    }

    async Task<string> SendAsync(HttpMethod method, string path, object? body, int seconds, bool retrySignIn = true, CancellationToken ct = default)
    {
        if (Base == null) throw new H_RobotException(NoAnswerText);
        for (var attempt = 0; ; attempt++)
        {
            await RequireOurRobotAsync(fresh: false, ct);
            using var req = Request(method, path, body, withToken: true);
            using var cts = Deadline(ct, seconds);
            try
            {
                using var resp = await Http.SendAsync(req, cts.Token);
                if (resp.IsSuccessStatusCode)
                {
                    // the robot had no id when this PC signed in to it, and has one since it started again
                    if (PinnedId == null) Accepted();
                    return await resp.Content.ReadAsStringAsync(cts.Token);
                }
                if (resp.StatusCode != HttpStatusCode.Unauthorized) throw await RefusalAsync(resp, cts.Token);
            }
            catch (Exception e) when (e is HttpRequestException or OperationCanceledException)
            {
                checkedEpoch = -1; // gone quiet: maybe another network, the next request looks again
                throw new H_RobotException(NoAnswerText);
            }

            checkedEpoch = -1;
            if (attempt == 0 && retrySignIn && password != null)
            {
                var again = await SignInAsync(password, ct);
                if (again == H_SignIn.Ok)
                {
                    await RereadStatusAsync(ct);
                    continue;
                }
                // refused because a stranger's robot answers now: the token stays for home, the app says why
                if (again == H_SignIn.OtherRobot) throw new H_RobotException(OtherRobotText);
            }
            Token = null;
            throw new H_RobotException("Please sign in again.", HttpStatusCode.Unauthorized);
        }
    }

    /// <summary>Why the robot, or the relay in front of it, didn't do what it was asked.</summary>
    async Task<H_RobotException> RefusalAsync(HttpResponseMessage resp, CancellationToken ct)
    {
        var said = await SentenceAsync(resp, plainText: false, ct);
        if (ViaRelay && said == null)
        {
            // the relay's own answers are no JSON; the robot's are
            if (resp.StatusCode == HttpStatusCode.NotFound) return new H_RobotException(RelayRefused, resp.StatusCode);
            if (resp.StatusCode is HttpStatusCode.BadGateway or HttpStatusCode.ServiceUnavailable)
                return new H_RobotException(RelayNoRobot, resp.StatusCode);
        }
        return new H_RobotException(said ?? (resp.StatusCode == HttpStatusCode.Forbidden ? "The robot allows this only at home."
            : "The robot couldn't do that right now."), resp.StatusCode);
    }

    /// <summary>
    /// The robot's own sentence in a refusal: out of its JSON, or a short plain text where it answers with one. Null when
    /// there is none for people (the JSON of an internal error, 500, holds a program's words).
    /// </summary>
    static async Task<string?> SentenceAsync(HttpResponseMessage resp, bool plainText, CancellationToken ct)
    {
        if (resp.StatusCode == HttpStatusCode.InternalServerError && !plainText) return null;
        var text = (await resp.Content.ReadAsStringAsync(ct)).Trim();
        string? said;
        try
        {
            var body = JsonSerializer.Deserialize<ErrorBody>(text, Json);
            said = new[] { body?.Detail, body?.Title, body?.Error }.FirstOrDefault(s => !string.IsNullOrWhiteSpace(s))?.Trim();
        }
        catch (JsonException)
        {
            said = plainText ? text : null;
        }
        if (said is not { Length: > 0 and < 200 }) return null;
        said = char.ToUpperInvariant(said[0]) + said[1..];
        return said[^1] is '.' or '!' or '?' ? said : said + ".";
    }

    HttpRequestMessage Request(HttpMethod method, string path, object? body, bool withToken)
    {
        var req = new HttpRequestMessage(method, new Uri(Base ?? Home, path));
        if (ViaRelay) req.Headers.Add("X-Relay-Key", Relay!.Key);
        if (withToken && Token != null) req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", Token);
        if (body != null) req.Content = new StringContent(JsonSerializer.Serialize(body, Json), Encoding.UTF8, "application/json");
        return req;
    }

    static CancellationTokenSource Deadline(CancellationToken ct, int seconds)
    {
        var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
        cts.CancelAfter(TimeSpan.FromSeconds(seconds));
        return cts;
    }

    sealed class TokenBody { public string? Token { get; set; } }
    sealed class SoftwareBody { public string? State { get; set; } public string? Error { get; set; } }
    sealed class ErrorBody
    {
        public string? Title { get; set; }
        public string? Detail { get; set; }
        public string? Error { get; set; }
    }
}
