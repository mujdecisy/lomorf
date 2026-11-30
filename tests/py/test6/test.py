
class foo:
    a: int
    b: str|None

def bar(param: foo|None) -> str|None:
    if param is None:
        return None
    
    mystr: str|None = None
    if param.b is not None:
        mystr = param.b

    return mystr