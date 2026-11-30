export function status(target) {
  return (text, error = false) => {
    target.textContent = text;
    target.classList.toggle('error', error);
  };
}
