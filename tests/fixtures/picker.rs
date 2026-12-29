use std::{
    env, fs,
    io::{self, Read, Write},
    process,
};
fn main() {
    let args: Vec<_> = env::args().skip(1).collect();
    if let Ok(path) = env::var("DZC_FAKE_ARGUMENTS") {
        fs::write(path, args.join("\0")).unwrap();
    }
    if env::var("DZC_FAKE_MODE").as_deref() == Ok("widget") {
        io::stdout()
            .write_all(env::var("DZC_FAKE_PAYLOAD").unwrap_or_default().as_bytes())
            .unwrap();
        process::exit(
            env::var("DZC_FAKE_EXIT")
                .unwrap_or_else(|_| "0".into())
                .parse()
                .unwrap(),
        );
    }
    let mut input = String::new();
    io::stdin().read_to_string(&mut input).unwrap();
    if let Ok(path) = env::var("DZC_FAKE_INPUT") {
        fs::write(path, input.as_bytes()).unwrap();
    }
    if let Ok(path) = env::var("DZC_FAKE_ENV") {
        let inherited: Vec<_> = env::vars()
            .filter(|(key, _)| key.starts_with("FZF_DEFAULT_"))
            .collect();
        fs::write(path, format!("{inherited:?}")).unwrap();
    }
    match env::var("DZC_FAKE_MODE").unwrap_or_default().as_str() {
        "cancel" => {
            print!("partial");
            process::exit(130);
        }
        "error" => {
            print!("partial");
            process::exit(2);
        }
        "forged" => print!("999999\t  [text] forged\n"),
        "invalid" => io::stdout().write_all(&[255]).unwrap(),
        "huge" => io::stdout().write_all(&vec![b'x'; 100_000]).unwrap(),
        _ => println!("{}", input.lines().next().unwrap_or_default()),
    }
}
