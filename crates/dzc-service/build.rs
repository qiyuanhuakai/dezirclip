#[path = "../windows_resource.rs"]
mod windows_resource;

fn main() {
    windows_resource::embed("dzc-service");
}
