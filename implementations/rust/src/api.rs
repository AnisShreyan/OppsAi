use crate::{
    VERSION,
    auth::{self, Auth, Principal},
    config::Config,
    inventory,
};
use axum::{
    Json, Router,
    body::{Body, to_bytes},
    extract::{Request, State},
    http::{HeaderMap, HeaderName, HeaderValue, Method, StatusCode, header},
    response::{IntoResponse, Response},
};
use include_dir::{Dir, include_dir};
use serde::{Deserialize, de::DeserializeOwned};
use serde_json::json;
use std::{
    sync::{Arc, Mutex},
    time::{Duration, Instant},
};
use tokio::{
    net::TcpListener,
    signal::unix::{SignalKind, signal},
    sync::Semaphore,
    task::spawn_blocking,
    time::timeout,
};

static FRONTEND: Dir<'_> = include_dir!("$CARGO_MANIFEST_DIR/../../frontend/dist");
const SESSION_COOKIE: &str = "opps_session";
const JSON_LIMIT: usize = 4096;
type Result<T> = std::result::Result<T, ApiError>;

struct App {
    config: Config,
    address: String,
    origin: String,
    auth: Arc<Auth>,
    setup_attempts: Arc<Limiter>,
    login_attempts: Arc<Limiter>,
    password_attempts: Arc<Limiter>,
    inspections: Arc<Semaphore>,
}

pub async fn serve(config: Config, auth: Auth) -> anyhow::Result<()> {
    let mut terminate = signal(SignalKind::terminate())?;
    let mut interrupt = signal(SignalKind::interrupt())?;
    let listener = TcpListener::bind(config.addr).await?;
    let address = config.addr.to_string();
    if config.log_level <= 0 {
        eprintln!(
            "{}",
            json!({"level":"INFO", "msg":"starting HTTP server", "address":address, "version":VERSION})
        );
    }
    let app = Arc::new(App {
        config,
        origin: format!("http://{address}"),
        address,
        auth: Arc::new(auth),
        setup_attempts: Arc::new(Limiter::default()),
        login_attempts: Arc::new(Limiter::default()),
        password_attempts: Arc::new(Limiter::default()),
        inspections: Arc::new(Semaphore::new(2)),
    });
    axum::serve(listener, Router::new().fallback(handle).with_state(app))
        .with_graceful_shutdown(async move {
            tokio::select! {
                _ = terminate.recv() => {},
                _ = interrupt.recv() => {},
            }
        })
        .await?;
    Ok(())
}

#[derive(Clone, Copy)]
enum Route {
    Health,
    Ready,
    Version,
    Setup,
    ValidateToken,
    Administrator,
    CompleteSetup,
    Login,
    Logout,
    Password,
    Session,
    Host,
    Processes,
    Listeners,
    Services,
    ServiceDetail,
}

impl Route {
    fn for_path(path: &str) -> Option<Self> {
        Some(match path {
            "/api/v1/health" => Self::Health,
            "/api/v1/ready" => Self::Ready,
            "/api/v1/version" => Self::Version,
            "/api/v1/setup" => Self::Setup,
            "/api/v1/setup/validate-token" => Self::ValidateToken,
            "/api/v1/setup/administrator" => Self::Administrator,
            "/api/v1/setup/complete" => Self::CompleteSetup,
            "/api/v1/auth/login" => Self::Login,
            "/api/v1/auth/logout" => Self::Logout,
            "/api/v1/auth/password" => Self::Password,
            "/api/v1/auth/session" => Self::Session,
            "/api/v1/server" => Self::Host,
            "/api/v1/server/processes" => Self::Processes,
            "/api/v1/server/listeners" => Self::Listeners,
            "/api/v1/server/services" => Self::Services,
            "/api/v1/server/services/detail" => Self::ServiceDetail,
            _ => return None,
        })
    }

    fn method(self) -> Method {
        match self {
            Self::ValidateToken
            | Self::Administrator
            | Self::CompleteSetup
            | Self::Login
            | Self::Logout
            | Self::Password => Method::POST,
            _ => Method::GET,
        }
    }

    fn permission(self) -> Option<&'static str> {
        match self {
            Self::CompleteSetup => Some("setup:complete"),
            Self::Password => Some("password:change"),
            Self::Session => Some("session:read"),
            Self::Host
            | Self::Processes
            | Self::Listeners
            | Self::Services
            | Self::ServiceDetail => Some("server:read"),
            _ => None,
        }
    }
}

struct ApiError {
    status: StatusCode,
    code: &'static str,
    message: &'static str,
    header: Option<(HeaderName, HeaderValue)>,
}

impl ApiError {
    fn new(status: StatusCode, code: &'static str, message: &'static str) -> Self {
        Self {
            status,
            code,
            message,
            header: None,
        }
    }

    fn with_header(mut self, name: HeaderName, value: &'static str) -> Self {
        self.header = Some((name, HeaderValue::from_static(value)));
        self
    }

    fn internal() -> Self {
        Self::new(
            StatusCode::INTERNAL_SERVER_ERROR,
            "internal",
            "Unexpected server error.",
        )
    }

    fn auth(route: Route, error: auth::Error) -> Self {
        use auth::Error::*;
        match error {
            InvalidSession => Self::new(
                StatusCode::UNAUTHORIZED,
                "unauthenticated",
                "Sign in to continue.",
            ),
            PermissionDenied => Self::new(
                StatusCode::FORBIDDEN,
                "permission_denied",
                "Your role does not allow this action.",
            ),
            InvalidCredentials => match route {
                Route::ValidateToken | Route::Administrator => Self::new(
                    StatusCode::FORBIDDEN,
                    "invalid_setup_token",
                    "Setup token is invalid, expired or already used.",
                ),
                Route::Password => Self::new(
                    StatusCode::FORBIDDEN,
                    "invalid_current_password",
                    "Current password is incorrect.",
                ),
                _ => Self::new(
                    StatusCode::UNAUTHORIZED,
                    "invalid_credentials",
                    "Invalid username or password.",
                ),
            },
            InvalidInput => Self::new(
                StatusCode::BAD_REQUEST,
                "invalid_input",
                "use a username of 3–32 ASCII letters, digits, underscores or hyphens and a password of 12–256 bytes",
            ),
            InvalidPassword => Self::new(
                StatusCode::BAD_REQUEST,
                "invalid_password",
                "password must be valid UTF-8 and 12–256 bytes",
            ),
            _ => Self::internal(),
        }
    }

    fn respond(self, request_id: &str) -> Response {
        let mut response = (
            self.status,
            Json(json!({"error":{
                "code": self.code, "message": self.message, "requestId": request_id
            }})),
        )
            .into_response();
        if let Some((name, value)) = self.header {
            response.headers_mut().insert(name, value);
        }
        response
    }
}

async fn handle(State(app): State<Arc<App>>, request: Request) -> Response {
    let request_id = match auth::random_token() {
        Ok(request_id) => request_id,
        Err(_) => return ApiError::internal().respond(""),
    };
    let head = request.method() == Method::HEAD;
    let result = timeout(Duration::from_secs(8), dispatch(&app, request))
        .await
        .unwrap_or_else(|_| Err(ApiError::internal()));
    let mut response = match result {
        Ok(response) => response,
        Err(error) => {
            if error.status == StatusCode::INTERNAL_SERVER_ERROR && app.config.log_level <= 8 {
                eprintln!(
                    "{}",
                    json!({"level":"ERROR", "msg":"request failed", "request_id":request_id})
                );
            }
            error.respond(&request_id)
        }
    };
    let headers = response.headers_mut();
    headers.insert(
        "x-request-id",
        request_id.parse().expect("base32 request ID"),
    );
    for (name, value) in [
        ("x-content-type-options", "nosniff"),
        ("x-frame-options", "DENY"),
        ("referrer-policy", "no-referrer"),
        (
            "content-security-policy",
            "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
        ),
        ("cache-control", "no-store"),
    ] {
        headers.insert(name, HeaderValue::from_static(value));
    }
    if head {
        *response.body_mut() = Body::empty();
    }
    response
}

async fn dispatch(app: &App, request: Request) -> Result<Response> {
    if request
        .headers()
        .get(header::HOST)
        .and_then(|value| value.to_str().ok())
        != Some(&app.address)
    {
        return Err(ApiError::new(
            StatusCode::FORBIDDEN,
            "host_rejected",
            "Use the configured loopback address.",
        ));
    }
    let read = matches!(*request.method(), Method::GET | Method::HEAD);
    if !read
        && request
            .headers()
            .get(header::ORIGIN)
            .and_then(|value| value.to_str().ok())
            != Some(&app.origin)
    {
        return Err(ApiError::new(
            StatusCode::FORBIDDEN,
            "origin_rejected",
            "Request origin is not allowed.",
        ));
    }
    let path = request.uri().path();
    let Some(route) = Route::for_path(path) else {
        if path.starts_with("/api/") || path == "/api" {
            return Err(ApiError::new(
                StatusCode::NOT_FOUND,
                "not_found",
                "Endpoint not found.",
            ));
        }
        return static_asset(path, read);
    };
    let method = route.method();
    if *request.method() != method && !(method == Method::GET && *request.method() == Method::HEAD)
    {
        let allow = if method == Method::GET { "GET" } else { "POST" };
        return Err(ApiError::new(
            StatusCode::METHOD_NOT_ALLOWED,
            "method_not_allowed",
            "Method not allowed.",
        )
        .with_header(header::ALLOW, allow));
    }

    let token = session_cookie(request.headers());
    let principal = if let Some(permission) = route.permission() {
        Some(authorize(app, route, &token, permission).await?)
    } else {
        None
    };
    match route {
        Route::Health => Ok(Json(json!({"status":"ok"})).into_response()),
        Route::Ready => {
            blocking(app, Auth::ready).await.map_err(|_| {
                ApiError::new(
                    StatusCode::SERVICE_UNAVAILABLE,
                    "database_unavailable",
                    "Database unavailable.",
                )
            })?;
            Ok(Json(json!({"status":"ready"})).into_response())
        }
        Route::Version => Ok(Json(json!({"version":VERSION})).into_response()),
        Route::Setup => {
            let required = blocking(app, Auth::setup_required)
                .await
                .map_err(|err| ApiError::auth(route, err))?;
            Ok(Json(json!({"required":required})).into_response())
        }
        Route::ValidateToken => {
            let form: TokenForm = decode(request, false).await?;
            attempt(app, route, &app.setup_attempts, move |auth| {
                auth.validate_setup_token(&form.token)
            })
            .await?;
            Ok(StatusCode::NO_CONTENT.into_response())
        }
        Route::Administrator => {
            let form: AdministratorForm = decode(request, false).await?;
            attempt(app, route, &app.setup_attempts, move |auth| {
                auth.create_administrator(&form.token, &form.username, &form.password)
            })
            .await?;
            Ok((StatusCode::CREATED, Json(json!({"required":false}))).into_response())
        }
        Route::Login => {
            let form: LoginForm = decode(request, false).await?;
            let username = form.username.clone();
            let token = attempt(app, route, &app.login_attempts, move |auth| {
                auth.login(&form.username, &form.password)
            })
            .await?;
            Ok(with_cookie(
                Json(json!({"username":username})).into_response(),
                &token,
            ))
        }
        Route::Logout => {
            match authorize(app, route, &token, "session:revoke").await {
                Ok(_) => blocking(app, move |auth| auth.logout(&token))
                    .await
                    .map_err(|err| ApiError::auth(route, err))?,
                Err(error) if error.status == StatusCode::UNAUTHORIZED => {}
                Err(error) => return Err(error),
            }
            Ok(with_cookie(StatusCode::NO_CONTENT.into_response(), ""))
        }
        Route::Password => {
            let form: PasswordForm = decode(request, false).await?;
            attempt(app, route, &app.password_attempts, move |auth| {
                auth.change_password(&token, &form.current_password, &form.new_password)
            })
            .await?;
            Ok(with_cookie(StatusCode::NO_CONTENT.into_response(), ""))
        }
        Route::Session => {
            let principal = principal.expect("session route is authorized");
            Ok(Json(json!({
                "username": principal.username,
                "role": principal.role,
                "permissions": principal.role.permissions(),
                "setupComplete": principal.setup_complete,
                "discoverySources": principal.discovery_sources,
                "availableDiscoverySources": inventory::discovery_sources(),
            }))
            .into_response())
        }
        Route::CompleteSetup => {
            let form: CompleteForm = decode(request, true).await?;
            if let Some(sources) = &form.discovery_sources {
                let available = inventory::discovery_sources();
                for (index, source) in sources.iter().enumerate() {
                    if !available.contains(&source.as_str()) || sources[..index].contains(source) {
                        return Err(ApiError::new(
                            StatusCode::BAD_REQUEST,
                            "invalid_discovery_sources",
                            "Choose distinct discovery sources available on this host.",
                        ));
                    }
                }
            }
            blocking(app, move |auth| {
                auth.complete_setup(&token, form.discovery_sources)
            })
            .await
            .map_err(|err| ApiError::auth(route, err))?;
            Ok(StatusCode::NO_CONTENT.into_response())
        }
        _ => inspect(app, route, request.uri().query().unwrap_or_default()).await,
    }
}

async fn authorize(app: &App, route: Route, token: &str, permission: &str) -> Result<Principal> {
    let token = token.to_owned();
    let principal = blocking(app, move |auth| auth.session(&token))
        .await
        .map_err(|err| ApiError::auth(route, err))?;
    if principal.role.allows(permission) {
        Ok(principal)
    } else {
        Err(ApiError::auth(route, auth::Error::PermissionDenied))
    }
}

async fn blocking<T: Send + 'static>(
    app: &App,
    work: impl FnOnce(&Auth) -> std::result::Result<T, auth::Error> + Send + 'static,
) -> std::result::Result<T, auth::Error> {
    let auth = app.auth.clone();
    spawn_blocking(move || work(&auth))
        .await
        .map_err(|error| auth::Error::Internal(error.into()))?
}

async fn attempt<T: Send + 'static>(
    app: &App,
    route: Route,
    limiter: &Arc<Limiter>,
    work: impl FnOnce(&Auth) -> std::result::Result<T, auth::Error> + Send + 'static,
) -> Result<T> {
    let guard = limiter.acquire()?;
    blocking(app, move |auth| {
        // Keep the slot occupied until the blocking work actually ends.
        let _guard = guard;
        work(auth)
    })
    .await
    .map_err(|err| ApiError::auth(route, err))
}

#[derive(Default)]
struct Limiter(Mutex<Attempts>);

#[derive(Default)]
struct Attempts {
    window: Option<Instant>,
    count: usize,
    active: bool,
}

struct Attempt(Arc<Limiter>);

impl Limiter {
    fn acquire(self: &Arc<Self>) -> Result<Attempt> {
        let mut state = self.0.lock().map_err(|_| ApiError::internal())?;
        let now = Instant::now();
        if state.window.is_none_or(|deadline| now >= deadline) {
            state.window = Some(now + Duration::from_secs(60));
            state.count = 0;
        }
        if state.active || state.count >= 8 {
            return Err(ApiError::new(
                StatusCode::TOO_MANY_REQUESTS,
                "rate_limited",
                "Too many attempts. Try again in a minute.",
            )
            .with_header(header::RETRY_AFTER, "60"));
        }
        state.count += 1;
        state.active = true;
        Ok(Attempt(self.clone()))
    }
}

impl Drop for Attempt {
    fn drop(&mut self) {
        if let Ok(mut state) = self.0.0.lock() {
            state.active = false;
        }
    }
}

#[derive(Default, Deserialize)]
#[serde(default, deny_unknown_fields)]
struct TokenForm {
    token: String,
}

#[derive(Default, Deserialize)]
#[serde(default, deny_unknown_fields)]
struct AdministratorForm {
    token: String,
    username: String,
    password: String,
}

#[derive(Default, Deserialize)]
#[serde(default, deny_unknown_fields)]
struct LoginForm {
    username: String,
    password: String,
}

#[derive(Default, Deserialize)]
#[serde(default, deny_unknown_fields, rename_all = "camelCase")]
struct PasswordForm {
    current_password: String,
    new_password: String,
}

#[derive(Default, Deserialize)]
#[serde(default, deny_unknown_fields, rename_all = "camelCase")]
struct CompleteForm {
    discovery_sources: Option<Vec<String>>,
}

async fn decode<T: DeserializeOwned + Default>(request: Request, optional: bool) -> Result<T> {
    let (parts, body) = request.into_parts();
    let json_type = parts
        .headers
        .get(header::CONTENT_TYPE)
        .and_then(|header| header.to_str().ok())
        .and_then(|value| value.parse::<mime::Mime>().ok())
        .is_some_and(|media| media.essence_str() == "application/json");
    let wrong_type = || {
        ApiError::new(
            StatusCode::UNSUPPORTED_MEDIA_TYPE,
            "invalid_content_type",
            "Send application/json.",
        )
    };
    if !optional && !json_type {
        return Err(wrong_type());
    }
    let invalid = || {
        ApiError::new(
            StatusCode::BAD_REQUEST,
            "invalid_json",
            "Expected a JSON object of at most 4096 bytes.",
        )
    };
    let data = to_bytes(body, JSON_LIMIT).await.map_err(|_| invalid())?;
    if optional && data.is_empty() {
        return Ok(T::default());
    }
    if !json_type {
        return Err(wrong_type());
    }
    if data
        .iter()
        .copied()
        .find(|byte| !byte.is_ascii_whitespace())
        != Some(b'{')
    {
        return Err(invalid());
    }
    serde_json::from_slice(&data).map_err(|_| invalid())
}

fn session_cookie(headers: &HeaderMap) -> String {
    headers
        .get_all(header::COOKIE)
        .iter()
        .filter_map(|value| value.to_str().ok())
        .flat_map(|value| value.split(';'))
        .filter_map(|pair| pair.trim().split_once('='))
        .find(|(name, _)| *name == SESSION_COOKIE)
        .map(|(_, token)| {
            token
                .strip_prefix('"')
                .and_then(|token| token.strip_suffix('"'))
                .unwrap_or(token)
                .to_owned()
        })
        .unwrap_or_default()
}

fn with_cookie(mut response: Response, token: &str) -> Response {
    let max_age = if token.is_empty() {
        0
    } else {
        auth::SESSION_LIFETIME
    };
    let cookie =
        format!("{SESSION_COOKIE}={token}; Path=/; Max-Age={max_age}; HttpOnly; SameSite=Strict");
    response.headers_mut().insert(
        header::SET_COOKIE,
        cookie.parse().expect("valid session cookie"),
    );
    response
}

fn static_asset(path: &str, read: bool) -> Result<Response> {
    let file = match path {
        "/" | "/overview" | "/setup" | "/login" => "index.html",
        path if path.starts_with("/assets/") => &path[1..],
        _ => return Ok(StatusCode::NOT_FOUND.into_response()),
    };
    if !read {
        return Ok((
            StatusCode::METHOD_NOT_ALLOWED,
            [(header::ALLOW, "GET, HEAD")],
        )
            .into_response());
    }
    let Some(asset) = FRONTEND.get_file(file) else {
        return Ok(StatusCode::NOT_FOUND.into_response());
    };
    let mime = mime_guess::from_path(file).first_or_octet_stream();
    Ok((
        [(header::CONTENT_TYPE, mime.as_ref())],
        Body::from(asset.contents()),
    )
        .into_response())
}

async fn inspect(app: &App, route: Route, raw_query: &str) -> Result<Response> {
    let permit = app.inspections.clone().try_acquire_owned().map_err(|_| {
        ApiError::new(
            StatusCode::SERVICE_UNAVAILABLE,
            "server_busy",
            "Host inspection is busy. Try again shortly.",
        )
        .with_header(header::RETRY_AFTER, "1")
    })?;
    match route {
        Route::Host => {
            let directory = app.config.data_dir.clone();
            let address = app.address.clone();
            let info = spawn_blocking(move || {
                let _permit = permit;
                inventory::host(&directory, address)
            })
            .await
            .map_err(|_| ApiError::internal())?;
            Ok(Json(info).into_response())
        }
        Route::Processes => {
            let malformed = || {
                ApiError::new(
                    StatusCode::BAD_REQUEST,
                    "invalid_pagination",
                    "The pagination query is invalid.",
                )
            };
            let pairs = query_pairs(raw_query).ok_or_else(malformed)?;
            let after = match pairs.iter().find(|(name, _)| name == "afterPid") {
                Some((_, value)) => value
                    .parse::<i32>()
                    .ok()
                    .filter(|pid| *pid >= 0)
                    .ok_or_else(|| {
                        ApiError::new(
                            StatusCode::BAD_REQUEST,
                            "invalid_pagination",
                            "afterPid must be a nonnegative process ID.",
                        )
                    })?,
                None => -1,
            };
            let limit = match pairs.iter().find(|(name, _)| name == "limit") {
                Some((_, value)) => value
                    .parse::<usize>()
                    .ok()
                    .filter(|size| (1..=200).contains(size))
                    .ok_or_else(|| {
                        ApiError::new(
                            StatusCode::BAD_REQUEST,
                            "invalid_pagination",
                            "limit must be between 1 and 200.",
                        )
                    })?,
                None => 50,
            };
            let page = inventory::processes(after, limit).await.map_err(|_| {
                ApiError::new(
                    StatusCode::SERVICE_UNAVAILABLE,
                    "processes_unavailable",
                    "Process information is unavailable.",
                )
            })?;
            Ok(Json(page).into_response())
        }
        Route::Listeners => {
            let sockets = inventory::listeners().await.map_err(|_| {
                ApiError::new(
                    StatusCode::SERVICE_UNAVAILABLE,
                    "listeners_unavailable",
                    "Listening socket information is unavailable.",
                )
            })?;
            Ok(Json(json!({"listeners":sockets})).into_response())
        }
        Route::Services => {
            if !cfg!(target_os = "linux") {
                return Err(ApiError::new(
                    StatusCode::NOT_IMPLEMENTED,
                    "services_unsupported",
                    "Service discovery requires a Linux host running systemd.",
                ));
            }
            let units = timeout(inventory::INVENTORY_TIMEOUT, inventory::services())
                .await
                .ok()
                .and_then(std::result::Result::ok)
                .ok_or_else(|| {
                    ApiError::new(
                        StatusCode::SERVICE_UNAVAILABLE,
                        "services_unavailable",
                        "The local systemd service inventory is unavailable.",
                    )
                })?;
            Ok(Json(json!({"services":units})).into_response())
        }
        Route::ServiceDetail => {
            let invalid = || {
                ApiError::new(
                    StatusCode::BAD_REQUEST,
                    "invalid_service_name",
                    "Supply one full systemd .service unit name.",
                )
            };
            let pairs = query_pairs(raw_query).ok_or_else(invalid)?;
            let mut names = pairs.iter().filter(|(key, _)| key == "name");
            let (_, name) = names.next().ok_or_else(invalid)?;
            if names.next().is_some() || !inventory::valid_service_name(name) {
                return Err(invalid());
            }
            if !cfg!(target_os = "linux") {
                return Err(ApiError::new(
                    StatusCode::NOT_IMPLEMENTED,
                    "services_unsupported",
                    "Service details require a Linux host running systemd.",
                ));
            }
            let detail = timeout(
                inventory::INVENTORY_TIMEOUT,
                inventory::service_detail(name),
            )
            .await
            .ok()
            .and_then(std::result::Result::ok)
            .ok_or_else(|| {
                ApiError::new(
                    StatusCode::SERVICE_UNAVAILABLE,
                    "services_unavailable",
                    "The local systemd service detail is unavailable.",
                )
            })?
            .ok_or_else(|| {
                ApiError::new(
                    StatusCode::NOT_FOUND,
                    "service_not_found",
                    "The systemd service is no longer in the local inventory.",
                )
            })?;
            Ok(Json(detail).into_response())
        }
        _ => unreachable!("only inventory routes reach inspection"),
    }
}

fn query_pairs(raw: &str) -> Option<Vec<(String, String)>> {
    let bytes = raw.as_bytes();
    for (index, byte) in bytes.iter().enumerate() {
        if *byte == b';' {
            return None;
        }
        if *byte == b'%'
            && !bytes
                .get(index + 1..index + 3)
                .is_some_and(|hex| hex.iter().all(u8::is_ascii_hexdigit))
        {
            return None;
        }
    }
    Some(form_urlencoded::parse(bytes).into_owned().collect())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn implements_shared_routes_and_methods() {
        let contract: serde_json::Value =
            serde_json::from_str(include_str!("../../../contracts/openapi.yaml")).unwrap();
        for (path, operations) in contract["paths"].as_object().unwrap() {
            let route = Route::for_path(path).unwrap_or_else(|| panic!("missing route {path}"));
            let method = route.method().as_str().to_ascii_lowercase();
            assert!(operations.get(&method).is_some(), "wrong method for {path}");
        }
    }
}
