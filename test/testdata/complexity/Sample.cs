class Sample
{
    int Plain()
    {
        return 1;
    }

    int Branches(int a, int b, int[] xs)
    {
        int n = 0;
        if (a > 0 && b > 0)
        {
            n++;
        }
        else if (a < 0 || b < 0)
        {
            n--;
        }
        else
        {
            n = 2;
        }
        foreach (var x in xs)
        {
            if (x > 0)
            {
                n += x;
            }
        }
        for (int i = 0; i < 3; i++)
        {
            n += i;
        }
        while (n > 100)
        {
            n--;
        }
        do
        {
            n++;
        } while (n < 5);
        return n;
    }

    string Switches(int v, string s)
    {
        switch (v)
        {
            case 1:
                return "one";
            case 2:
            case 3:
                return "few";
            default:
                return "other";
        }
    }

    string Arrows(int v, string s)
    {
        return v switch
        {
            1 => "one",
            2 => "two",
            _ => s ?? "other",
        };
    }

    string Tries(System.Action f)
    {
        try
        {
            f();
        }
        catch (System.InvalidOperationException)
        {
            return f != null ? "a" : "b";
        }
        catch (System.Exception)
        {
            return "c";
        }
        finally
        {
            f();
        }
        return "";
    }

    System.Func<int> Closure(int[] xs)
    {
        System.Func<int> g = () =>
        {
            if (xs.Length > 0)
            {
                return 1;
            }
            return 0;
        };
        int Local(int y)
        {
            return y > 0 ? 1 : 0;
        }
        return g;
    }

    int Deep(int a, int b, int c)
    {
        if (a > 0)
        {
            for (int x = 0; x < b; x++)
            {
                if (c > 0)
                {
                    return 1;
                }
            }
        }
        return 0;
    }

    Sample(int a)
    {
        if (a > 0 && a < 5)
        {
            n = a;
        }
    }

    int Delegate(int a)
    {
        System.Func<int, int> f = delegate (int y)
        {
            return y > 0 ? 1 : 0;
        };
        return f(a);
    }
}
